import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import '../route/itinerary.dart';
import '../route/station_name.dart';
import 'geo.dart' as geo;
import 'leg_tracker.dart';
import 'nearby_station.dart';
import 'platform_wait.dart';
import 'underground_detector.dart';

/// 계획에 없는 역에 열차를 타러 들어갔는지, 들어갔다가 타지 않고 나왔는지 본다. 지상에서 내려와 있거나 계단으로 올라와 있는 동안
/// 가까운 역을 서버에 묻고 PlatformWaitDetector 로 판정한다. 폰이 지상에서 잰 기압이 없으면 깊이를 몰라 판정하지 않는다.
class StationEntryDetector {
  StationEntryDetector(
    this._api,
    this._tracker,
    this._underground, {
    required this._destination,
  });

  /// 이보다 나쁜 위치로는 다른 역을 고를 수 있어 쓰지 않는다. 지하 역에서는 100m 로 잡히기도 한다.
  static const _maxAccuracyMeters = 100.0;

  /// 물은 자리에서 이만큼 움직였으면 역을 다시 묻는다.
  static const _askAgainMeters = 100.0;
  static const _askGap = Duration(seconds: 10);

  /// 한자리에 서 있는 것으로 판정할 때 역에서 이 안이어야 한다. 역 밖 지하상가에 서 있는 것과 가른다.
  static const _standNearMeters = 150.0;

  /// 목적지가 역에서 이 안이면 걸어갈 거리라 열차를 타러 온 것으로 보지 않는다.
  static const _walkableMeters = 1000.0;

  /// 다시 찾지 못했을 때 이 간격보다 자주 다시 찾지 않는다.
  static const _replanGap = Duration(minutes: 1);

  /// 타지 않고 나온 자리로 쓸 위치의 정확도와, 나온 것으로 보는 연속 표본 수. 열차를 타고 가는 동안 지난 역 자리가 다시 찍히기도
  /// 한다(실측).
  static const _leftAccuracyMeters = 50.0;
  static const _leftFixes = 3;

  /// 고가 승강장에서 기압이 오르기 시작한 곳의 이 안(약 2.5m)으로 돌아오면 길로 내려온 것이다.
  static const _backDownHpa = 0.3;

  final ApiClient _api;
  final LegTracker _tracker;
  final UndergroundDetector _underground;
  final LatLng _destination;

  /// 내려와 있거나 올라와 있는 동안의 판정기. 땅 높이에 있거나 보지 않는 구간이거나 폰이 잰 지상 기준이 없으면 null.
  PlatformWaitDetector? _platform;

  /// 고가 승강장으로 들어갔으면 오르기 시작한 곳의 기압(hPa). 지하로 들어갔으면 null.
  double? _enteredFootHpa;

  /// 땅 높이에 있는 동안 계속 바뀌는 번호. 역을 물은 뒤에 값이 달라졌으면 늦게 온 답을 버린다.
  int _visit = 0;
  NearbyStation? _station;
  LatLng? _here, _askedFrom;
  DateTime? _askedAt, _enteredAt, _leftAt;
  int _leftCount = 0;

  void observePressure(double pressureHpa, DateTime at) =>
      _platform?.observePressure(pressureHpa, at);

  void observePosition(LatLng here, double accuracyMeters, DateTime at) {
    if (accuracyMeters <= _maxAccuracyMeters) _here = here;
    _platform?.observePosition(here, accuracyMeters, at);
  }

  /// 지하 역이나 그 둘레 지하도에 있을 수 있는지. 내려와 있고 지상 GNSS 가 끊겼으며, 근처에 역이 없다는 답을 받지 않았다.
  bool mayBeInStation(DateTime at) =>
      _underground.staysBelow &&
      _underground.isGnssLost(at) &&
      (_station != null || _askedFrom == null);

  /// 열차를 타러 들어간 계획에 없는 역. 아니면 null. riding 은 아직 탈것 안이라는 뜻이다.
  NearbyStation? findEntered(DateTime at, {required bool riding}) {
    _forgetClimbElsewhere();
    final footHpa = _underground.climbFootHpa;
    if (!(_underground.staysBelow || footHpa != null) ||
        riding ||
        !_watchesLeg) {
      _visit++;
      _platform = null;
      _station = null;
      _askedFrom = null;
      return null;
    }
    // 폰이 잰 지상 기준이 없어 판정하지 못해도 mayBeInStation 이 쓰므로 묻는다.
    unawaited(_askStation(at));
    final groundHpa = footHpa ?? _underground.groundHpa;
    if (groundHpa == null) {
      _platform = null;
      return null;
    }
    final platform = _platform ??= PlatformWaitDetector(groundHpa: groundHpa);
    final station = _station;
    if (station == null ||
        _isPlanned(station) ||
        _measureMeters(station.position, _destination) < _walkableMeters ||
        _isWithin(_enteredAt, at, _replanGap)) {
      return null;
    }
    final waiting = footHpa == null
        ? _underground.isGnssLost(at) &&
              platform.isWaiting(station, at, canStand: _canStandAt(station))
        : _isNear(station) && platform.isWaitingAbove(station, at);
    if (!waiting) return null;
    _enteredAt = at;
    _enteredFootHpa = footHpa;
    return station;
  }

  /// 가까운 역의 답이 왔는데 고가 승강장이 있을 역이 아니면 육교를 올랐거나 지하도에서 길로 올라온 것이다.
  void _forgetClimbElsewhere() {
    if (_underground.climbFootHpa == null || _askedFrom == null) return;
    final station = _station;
    if (station != null && PlatformWaitDetector.mayBeElevated(station)) return;
    _underground.forgetClimb();
  }

  /// 역에 들어가 갈아 끼운 구간 boarding 의 열차를 기다리다 타지 않고 지상으로 나왔는지. waiting 은 아직 그 역에서 기다리는
  /// 중(TrainWait.waiting)이라는 뜻이다.
  bool hasLeftUnboarded(
    Leg? boarding,
    double accuracyMeters,
    DateTime at, {
    required bool waiting,
  }) {
    if (boarding == null ||
        !identical(boarding, _tracker.current) ||
        !waiting ||
        accuracyMeters > _leftAccuracyMeters ||
        !_isBackOnStreet ||
        _isWithin(_leftAt, at, _replanGap)) {
      _leftCount = 0;
      return false;
    }
    if (++_leftCount < _leftFixes) return false;
    _leftCount = 0;
    _leftAt = at;
    return true;
  }

  /// 들어갔던 승강장에서 길로 나왔는지. 고가 승강장도 지상이라 level 대신 오르기 시작한 곳의 기압과 견준다.
  bool get _isBackOnStreet {
    final footHpa = _enteredFootHpa, pressureHpa = _underground.pressureHpa;
    return footHpa == null
        ? _underground.level == GroundLevel.ground
        : pressureHpa != null && pressureHpa >= footHpa - _backDownHpa;
  }

  /// 걷는 구간과 버스 구간에서만 본다. 역 안 환승 통로와 지하철·철도 구간은 이미 계획한 역 안이다.
  bool get _watchesLeg {
    final leg = _tracker.current;
    return leg.mode == 'WALK'
        ? !leg.inStation
        : leg.transitLeg && !leg.ridesRail;
  }

  /// 버스를 기다리는 사람은 지하 정류장에도 서 있으므로 걷는 구간에서만 서 있는 것으로 판정한다.
  bool _canStandAt(NearbyStation station) =>
      _tracker.current.mode == 'WALK' && _isNear(station);

  bool _isNear(NearbyStation station) {
    final here = _here;
    return here != null &&
        _measureMeters(here, station.position) <= _standNearMeters;
  }

  /// 바로 다음에 탈 역이거나 방금 내린 역인지.
  bool _isPlanned(NearbyStation station) {
    final legs = _tracker.legs, i = _tracker.index;
    final name = formatStation(station.name);
    return (i + 1 < legs.length &&
            legs[i + 1].ridesRail &&
            formatStation(legs[i + 1].fromName) == name) ||
        (i > 0 &&
            legs[i - 1].ridesRail &&
            formatStation(legs[i - 1].toName) == name);
  }

  Future<void> _askStation(DateTime at) async {
    final visit = _visit, here = _here, askedFrom = _askedFrom;
    if (here == null || _isWithin(_askedAt, at, _askGap)) return;
    if (askedFrom != null &&
        _measureMeters(askedFrom, here) < _askAgainMeters) {
      return;
    }
    _askedAt = at;
    try {
      final station = await _api.fetchNearestStation(
        here.latitude,
        here.longitude,
      );
      if (visit != _visit) return;
      _station = station;
      _askedFrom = here;
    } catch (e) {
      // 못 받으면 _askGap 뒤에 다시 묻는다. 오류 내용에 좌표가 섞일 수 있어 종류만 찍는다.
      if (kDebugMode) debugPrint('nearest station failed: ${e.runtimeType}');
    }
  }

  static bool _isWithin(DateTime? since, DateTime at, Duration gap) =>
      since != null && at.difference(since) < gap;

  static double _measureMeters(LatLng from, LatLng to) =>
      geo.measureDistanceMeters(
        from.latitude,
        from.longitude,
        to.latitude,
        to.longitude,
      );
}
