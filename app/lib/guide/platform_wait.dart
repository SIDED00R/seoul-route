import 'package:latlong2/latlong.dart';

import 'geo.dart' as geo;
import 'nearby_station.dart';

/// 지상에서 내려오거나 올라온 뒤 역 승강장에서 열차를 기다리는지 판정한다. 승강장과 같은 깊이에 머무는지로 보고, 깊이를 모르는 지하
/// 승강장이 있거나 지하도와 구분되지 않을 만큼 얕게 내려왔거나 고가 승강장이면 한자리에 서 있는지로 본다. 임계값의 근거는
/// docs/guide-navigation.md "계획에 없는 역에 들어갔을 때" 에 있다.
class PlatformWaitDetector {
  PlatformWaitDetector({required this._groundHpa});

  /// 역 안 공기 15°C, 1기압에서 1hPa 에 해당하는 높이. 10~28°C 에서 4% 안으로 맞는다.
  static const _metersPerHpa = 8.3;
  static const _depthToleranceMeters = 3.0;

  /// 이보다 얕게 내려왔으면 지하 1층 지하도(5~7m)일 수 있다. 재는 오차 2m 를 더했다.
  static const _passageMeters = 9.0;
  static const _platformStay = Duration(seconds: 20);

  /// 이보다 낮은 고가 승강장은 재는 오차가 높이와 비슷해 보지 않는다.
  static const _elevatedMeters = 5.0;

  static const _standStay = Duration(seconds: 60);
  static const _standRadiusMeters = 30.0;
  static const _standRangeHpa = 0.4;
  static const _standAccuracyMeters = 30.0;
  static const _standFixes = 5;

  /// 기록이 이만큼까지 모자라도 정해 둔 시간 동안 머문 것으로 본다. 위치는 몇 초에 한 번 온다.
  static const _coverageGap = Duration(seconds: 8);

  final double _groundHpa;
  final List<(DateTime, double)> _pressures = [];
  final List<(DateTime, LatLng)> _fixes = [];

  void observePressure(double pressureHpa, DateTime at) {
    _pressures.add((at, pressureHpa));
    _pressures.removeWhere((sample) => at.difference(sample.$1) > _standStay);
  }

  void observePosition(LatLng here, double accuracyMeters, DateTime at) {
    if (accuracyMeters > _standAccuracyMeters) return;
    _fixes.add((at, here));
  }

  /// station 에 고가 승강장이 있을 수 있는지. 높이를 모르는 지상 승강장도 고가일 수 있다.
  static bool mayBeElevated(NearbyStation station) =>
      station.unknownSurface || _findElevated(station).isNotEmpty;

  static Iterable<double> _findElevated(NearbyStation station) => station
      .platformDepthsMeters
      .where((meters) => meters <= -_elevatedMeters);

  /// station 의 고가 승강장에서 기다리고 있는지.
  bool isWaitingAbove(NearbyStation station, DateTime at) =>
      _findElevated(station).any(_isAt) && _isStanding(at);

  /// station 의 지하 승강장에서 기다리고 있는지. canStand 가 거짓이면 한자리에 서 있는 것으로는 판정하지 않는다.
  bool isWaiting(NearbyStation station, DateTime at, {required bool canStand}) {
    final depths = station.platformDepthsMeters;
    if (depths.any((meters) => _staysAt(meters, at))) return true;
    if (!canStand) return false;
    final onPlatform = depths.any((meters) => meters > 0 && _isAt(meters));
    return (onPlatform || station.unknownUnderground) && _isStanding(at);
  }

  bool _isAt(double meters) =>
      _pressures.isNotEmpty && _isNear(_measureDepth(_pressures.last), meters);

  bool _staysAt(double meters, DateTime at) {
    final recent = _pressures.where(
      (sample) => at.difference(sample.$1) <= _platformStay,
    );
    return _covers(recent.firstOrNull?.$1, at, _platformStay) &&
        recent
            .map(_measureDepth)
            .every(
              (depth) => depth >= _passageMeters && _isNear(depth, meters),
            );
  }

  double _measureDepth((DateTime, double) sample) =>
      (sample.$2 - _groundHpa) * _metersPerHpa;

  static bool _isNear(double depth, double meters) =>
      (depth - meters).abs() <= _depthToleranceMeters;

  bool _isStanding(DateTime at) {
    _fixes.removeWhere((fix) => at.difference(fix.$1) > _standStay);
    if (_fixes.length < _standFixes ||
        !_covers(_fixes.first.$1, at, _standStay) ||
        !_covers(_pressures.firstOrNull?.$1, at, _standStay)) {
      return false;
    }
    final pressures = _pressures.map((sample) => sample.$2);
    final range =
        pressures.reduce((a, b) => a > b ? a : b) -
        pressures.reduce((a, b) => a < b ? a : b);
    return range <= _standRangeHpa &&
        _fixes.every(
          (fix) => _fixes.every(
            (other) => _measureMeters(fix.$2, other.$2) <= _standRadiusMeters,
          ),
        );
  }

  static bool _covers(DateTime? first, DateTime at, Duration stay) =>
      first != null && at.difference(first) >= stay - _coverageGap;

  static double _measureMeters(LatLng from, LatLng to) =>
      geo.measureDistanceMeters(
        from.latitude,
        from.longitude,
        to.latitude,
        to.longitude,
      );
}
