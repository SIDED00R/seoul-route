import 'package:latlong2/latlong.dart';

import '../../geometry.dart';
import '../../itinerary/itinerary.dart';

/// 대중교통 구간에서 아직 타는 역이나 정류장에 있는지(기다리는 중), 타고 가는 중인지 판정한다. 쓸 만한 위치가 있으면 위치로만
/// 정해 튄 표본에 바뀐 판정도 다음 표본에서 돌아오고, 위치가 끊긴 지하에서는 탈 차의 출발 시각으로 본다.
class BoardingWait {
  /// 위치 오차를 빼고도 탑승역에서 이만큼 떨어졌으면 열차로 떠난 것이다. 10칸 열차 길이 200m 보다 길게 잡았다.
  static const _leftStationMeters = 250.0;

  /// 정류장에서 이만큼 떨어졌으면 버스로 떠난 것이다. 정류장 근처를 서성이는 거리보다 길고 정류장 간격보다 짧게 잡았다.
  static const _leftStopMeters = 100.0;
  static const _maxAccuracyMeters = 100.0;

  /// 위치가 이만큼 끊기고 탈 차가 떠난 지 _departedMargin 이 지나면 탄 것으로 본다.
  static const _blindAfter = Duration(seconds: 20);
  static const _departedMargin = Duration(seconds: 30);

  /// 계획한 출발보다 이만큼 일찍 오는 열차부터 탈 수 있다고 본다. 그보다 이른 열차는 승강장에 닿기 전에 떠난다.
  static const _earlyMargin = Duration(minutes: 1);

  /// 다시 받은 도착 예정이 앞서 고른 차와 이만큼 안에 있으면 같은 차의 새 예측이다. 가장 짧은 배차보다 짧게 잡았다.
  static const _sameRideGap = Duration(seconds: 90);

  /// 고른 차가 온 지 이만큼 지나도 기다리고 있으면 그 차를 보낸 것이다.
  static const _missedAfter = Duration(minutes: 1);

  Leg? _leg;

  /// 탑승역에서 타야 하는 구간인지. 이미 타고 있으면 탑승역에서 잡힌 위치도 지나가는 중인 것이다.
  bool _mustBoard = false;
  bool _waiting = false;
  bool _mustArrive = false;
  DateTime? _lastFixAt;

  /// 이보다 먼저 오는 열차는 타지 못한다. 버스는 정류장에 닿아 구간이 시작하므로 null 이다.
  DateTime? _catchableFrom;
  DateTime? _rideAt;

  bool get waiting => _waiting;

  /// 내릴 역을 지나친 열차로 이 구간의 출발역까지 가는 중인지.
  bool get approaching => _mustArrive;

  /// 구간에 들어왔을 때 부른다. shift 는 계획보다 밀린 시간, riding 은 그 차를 이미 타고 있다는 뜻이고, mustArrive 는 다른 열차로
  /// 탑승역까지 가는 중이라 탑승역에 닿기 전의 위치로는 떠났다고 보지 않는다는 뜻이다.
  void enter(
    Leg leg, {
    required bool riding,
    Duration shift = Duration.zero,
    bool mustArrive = false,
  }) {
    _leg = leg;
    _mustBoard = leg.transitLeg && !riding;
    _waiting = _mustBoard;
    _mustArrive = mustArrive;
    _lastFixAt = null;
    _catchableFrom = leg.ridesRail
        ? DateTime.tryParse(leg.start)?.add(shift - _earlyMargin)
        : null;
    _rideAt = null;
  }

  /// 위치 표본을 넣는다. 탑승역에서 차를 기다리는 표본이면 true.
  bool update(LatLng here, double accuracyMeters, DateTime at) {
    if (accuracyMeters > _maxAccuracyMeters) return false;
    _lastFixAt = at;
    final atStation = !isAway(_leg!, here, accuracyMeters);
    if (atStation) _mustArrive = false;
    if (_mustBoard && !_mustArrive) _waiting = atStation;
    return _mustBoard && atStation;
  }

  /// 기다리는 동안 실시간 도착 시각들(이른 순)에서 탈 차를 골라 그 차가 오는 시각을 돌려준다. 모르면 null. 고른 차가 온 뒤에는
  /// 목록에서 사라져도 그 시각을 유지한다.
  DateTime? chooseRide(List<DateTime> arrivals, DateTime at) {
    if (!_waiting || _mustArrive) return null;
    final from = _catchableFrom, chosen = _rideAt;
    final next = arrivals
        .where((time) => from == null || !time.isBefore(from))
        .firstOrNull;
    if (next == null) return chosen;
    if (chosen == null ||
        next.difference(chosen) < _sameRideGap ||
        at.isAfter(chosen.add(_missedAfter))) {
      _rideAt = next;
    }
    return _rideAt;
  }

  /// 위치 없이 시간만 흘렀을 때 부른다. shift 는 계획보다 밀린 시간이다.
  void tick(DateTime at, Duration shift) {
    if (!_waiting) return;
    final last = _lastFixAt;
    if (last != null && at.difference(last) < _blindAfter) return;
    final start = DateTime.tryParse(_leg!.start);
    if (start != null && at.isAfter(start.add(shift + _departedMargin))) {
      _waiting = false;
    }
  }

  /// here 가 leg 를 타는 역이나 정류장을 벗어난 곳인지.
  static bool isAway(Leg leg, LatLng here, double accuracyMeters) =>
      measureDistanceMeters(
            here.latitude,
            here.longitude,
            leg.fromLatitude,
            leg.fromLongitude,
          ) -
          accuracyMeters >
      (leg.ridesRail ? _leftStationMeters : _leftStopMeters);
}
