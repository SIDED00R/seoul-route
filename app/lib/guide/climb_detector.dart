import 'package:latlong2/latlong.dart';

import 'geo.dart' as geo;

/// 지상에서 계단이나 에스컬레이터로 올라와 있는지 기압으로 본다. 고가 승강장에서도 정확한 위치가 잡혀 지상 기준 기압이 올라온
/// 높이로 바뀌므로, 오르기 시작한 곳의 기압을 따로 둔다. 임계값의 근거는 docs/guide-navigation.md "지상·지하 판정" 에 있다.
class ClimbDetector {
  /// 약 4m 를 이 시간 안에 오르면 계단이나 에스컬레이터다. 걸어서 오르는 언덕은 더 오래 걸린다.
  static const _climbHpa = 0.5;
  static const _climbWithin = Duration(seconds: 30);

  /// 오르기 시작한 곳의 이 안(약 2.5m)으로 돌아오면 내려온 것이다.
  static const _backDownHpa = 0.3;

  /// 마지막으로 오른 자리에서 이만큼 멀어지면 땅 높이가 달라졌을 수 있다. 승강장 끝까지 걷는 거리보다 길게 둔다.
  static const _nearMeters = 150.0;

  final List<(DateTime, double)> _recent = [];
  double? _footHpa;
  LatLng? _here, _climbedAt;

  /// 오르기 시작한 곳의 기압(hPa). 올라와 있지 않으면 null.
  double? get footHpa => _footHpa;

  void observePosition(LatLng here) {
    _here = here;
    final climbedAt = _climbedAt;
    if (climbedAt != null &&
        geo.measureDistanceMeters(
              climbedAt.latitude,
              climbedAt.longitude,
              here.latitude,
              here.longitude,
            ) >=
            _nearMeters) {
      _footHpa = null;
      _climbedAt = null;
    }
  }

  /// 지상에 있는 동안의 기압 센서 값(hPa)을 넣는다. 올라왔다가 막 내려왔으면 오르기 시작했던 곳의 기압, 아니면 null.
  double? observePressure(double pressureHpa, DateTime at) {
    _recent.add((at, pressureHpa));
    _recent.removeWhere((sample) => at.difference(sample.$1) > _climbWithin);
    final foot = _footHpa;
    if (foot != null && pressureHpa >= foot - _backDownHpa) {
      reset();
      return foot;
    }
    final lowestPlaceHpa = _recent
        .map((sample) => sample.$2)
        .reduce((a, b) => a > b ? a : b);
    if (lowestPlaceHpa - pressureHpa >= _climbHpa) {
      _footHpa ??= lowestPlaceHpa;
      _climbedAt = _here;
    }
    return null;
  }

  void reset() {
    _recent.clear();
    _footHpa = null;
    _climbedAt = null;
  }
}
