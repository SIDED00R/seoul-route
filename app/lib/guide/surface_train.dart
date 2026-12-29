import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import 'geo.dart' as geo;
import 'leg_tracker.dart';

/// 버스·따릉이·걷기로 안내하던 중에 지상 열차를 타고 가는지 본다. 열차 속도로 움직였으면 그동안의 위치가 지상 선로 위인지 서버에
/// 묻는다. 임계값의 근거는 docs/guide-navigation.md "계획에 없는 지상 열차를 탔을 때" 에 있다.
class SurfaceTrainDetector {
  SurfaceTrainDetector(this._api, this._tracker);

  /// 역 사이를 가는 열차는 _window 동안 곧은 거리로 _trainMeters 넘게 간다. 시내버스는 신호와 정류장에 서느라 대개 못 미친다.
  static const _window = Duration(seconds: 60);
  static const _trainMeters = 600.0;

  /// 기록이 이만큼까지 모자라도 _window 를 채운 것으로 본다. 위치는 몇 초에 한 번 온다.
  static const _coverageGap = Duration(seconds: 8);

  /// 위치가 이보다 오래 끊기면 터널일 수 있어 처음부터 다시 모은다.
  static const _maxFixGap = Duration(seconds: 15);
  static const _maxAccuracyMeters = 30.0;

  /// 계획한 버스의 노선에서 이 안이면 그 버스를 타고 가는 것으로 본다.
  static const _busLineMeters = 100.0;
  static const _askGap = Duration(seconds: 10);

  /// 열차로 확인한 뒤 다시 찾지 못했으면 이 간격으로 이 기간 동안 다시 시도한다. 서버는 역 300m 안에서만 답한다.
  static const _replanGap = Duration(seconds: 10);
  static const _replanFor = Duration(minutes: 5);
  static const _replanAccuracyMeters = 100.0;

  final ApiClient _api;
  final LegTracker _tracker;
  final List<_Fix> _fixes = [];
  DateTime? _askedAt, _confirmedAt, _replannedAt;

  /// 지상 열차를 타고 가는 것으로 확인됐고 아직 그에 맞게 다시 찾지 못했는지.
  bool get isRiding => _confirmedAt != null;

  /// 위치 표본을 넣는다. 지상 열차를 타고 가는 것으로 확인돼 이 자리에서 다시 찾을 때면 true. paused 면(재탐색·종료·도착 중)
  /// 위치만 모은다.
  bool update(
    LatLng here,
    double accuracyMeters,
    DateTime at, {
    required bool paused,
  }) {
    if (_tracker.mayRideRail) {
      _reset();
      return false;
    }
    final confirmedAt = _confirmedAt;
    if (confirmedAt == null) {
      _observe(_Fix(here, accuracyMeters, at));
      return false;
    }
    if (at.difference(confirmedAt) > _replanFor) {
      _reset();
      return false;
    }
    if (paused ||
        accuracyMeters > _replanAccuracyMeters ||
        _isWithin(_replannedAt, at, _replanGap)) {
      return false;
    }
    _replannedAt = at;
    return true;
  }

  /// 다시 찾은 여정으로 갈아 끼웠다. 열차로 확인하기 전에 도보 경로만 바꾼 것이면 모으던 위치를 그대로 둔다.
  void markReplanned() {
    if (isRiding) _reset();
  }

  void _observe(_Fix fix) {
    if (fix.accuracyMeters > _maxAccuracyMeters) return;
    if (_isOnPlannedBus(fix.here)) {
      _fixes.clear();
      return;
    }
    if (_fixes.isNotEmpty && fix.at.difference(_fixes.last.at) > _maxFixGap) {
      _fixes.clear();
    }
    _fixes.add(fix);
    _fixes.removeWhere((old) => fix.at.difference(old.at) > _window);
    final first = _fixes.first;
    final movedMeters =
        geo.measureDistanceMeters(
          first.here.latitude,
          first.here.longitude,
          fix.here.latitude,
          fix.here.longitude,
        ) -
        (first.accuracyMeters + fix.accuracyMeters);
    if (fix.at.difference(first.at) < _window - _coverageGap ||
        movedMeters < _trainMeters ||
        _isWithin(_askedAt, fix.at, _askGap)) {
      return;
    }
    unawaited(_confirm(fix.at));
  }

  bool _isOnPlannedBus(LatLng here) {
    final legs = _tracker.legs;
    for (var i = 0; i < legs.length; i++) {
      if (!legs[i].transitLeg || legs[i].ridesRail) continue;
      final projection = geo.projectOnPolyline(
        here.latitude,
        here.longitude,
        _tracker.points[i],
      );
      if (projection.distanceMeters <= _busLineMeters) return true;
    }
    return false;
  }

  Future<void> _confirm(DateTime at) async {
    _askedAt = at;
    try {
      final onTrack = await _api.isOnSurfaceTrack([
        for (final fix in _fixes) fix.here,
      ]);
      if (onTrack) _confirmedAt = at;
    } catch (e) {
      // 못 받으면 _askGap 뒤에 다시 묻는다. 오류 내용에 좌표가 섞일 수 있어 종류만 찍는다.
      if (kDebugMode) debugPrint('surface track failed: ${e.runtimeType}');
    }
  }

  void _reset() {
    _fixes.clear();
    _confirmedAt = null;
    _replannedAt = null;
  }

  static bool _isWithin(DateTime? since, DateTime at, Duration gap) =>
      since != null && at.difference(since) < gap;
}

class _Fix {
  const _Fix(this.here, this.accuracyMeters, this.at);

  final LatLng here;
  final double accuracyMeters;
  final DateTime at;
}
