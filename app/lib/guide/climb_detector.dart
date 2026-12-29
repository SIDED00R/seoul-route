import 'package:latlong2/latlong.dart';

import 'geo.dart' as geo;

/// 지상에서 계단이나 에스컬레이터로 올라와 있는지 기압으로 본다. 고가 승강장에서도 정확한 위치가 잡혀 지상 기준 기압이 올라온
/// 높이로 바뀌므로, 오르기 시작한 곳의 기압을 따로 둔다. 임계값의 근거는 docs/guide-navigation.md "지상·지하 판정" 에 있다.
class ClimbDetector {
  /// 약 4m 를 이 시간 안에 오르면 계단이나 에스컬레이터다. 걸어서 오르는 언덕은 더 오래 걸린다.
  static const _climbHpa = 0.5;
  static const _climbWithin = Duration(seconds: 30);

  /// 오르는 동안 이만큼 넘게 나아갔으면 계단이 아니라 버스로 언덕을 오른 것이다.
  static const _stairsMeters = 60.0;

  /// 정확도가 이보다 나쁜 위치는 계단에서도 _stairsMeters 넘게 튀어 나아간 거리를 재는 데 쓰지 않는다.
  static const _stairsAccuracyMeters = 30.0;

  /// 오르기 시작한 곳의 이 안(약 2.5m)으로 돌아오면 내려온 것이다.
  static const _backDownHpa = 0.3;

  /// 마지막으로 오른 자리에서 이만큼 멀어지면 땅 높이가 달라졌을 수 있다. 10량 승강장(약 200m)을 끝에서 끝까지 걸으면 넘는다.
  static const _nearMeters = 150.0;

  final List<({DateTime at, double hpa, LatLng? position})> _recent = [];
  double? _footHpa;
  LatLng? _here, _preciseHere, _climbedAt;

  /// 오르기 시작한 곳의 기압(hPa). 올라와 있지 않으면 null.
  double? get footHpa => _footHpa;

  void observePosition(LatLng here, double accuracyMeters) {
    _here = here;
    if (accuracyMeters <= _stairsAccuracyMeters) _preciseHere = here;
    if (_isBeyond(_climbedAt, here, _nearMeters)) {
      _footHpa = null;
      _climbedAt = null;
    }
  }

  /// 지상에 있는 동안의 기압 센서 값(hPa)을 넣는다. 올라왔다가 막 내려왔으면 오르기 시작했던 곳의 기압, 아니면 null.
  double? observePressure(double pressureHpa, DateTime at) {
    final here = _preciseHere;
    _recent.add((at: at, hpa: pressureHpa, position: here));
    _recent.removeWhere(
      (sample) =>
          at.difference(sample.at) > _climbWithin ||
          _isBeyond(sample.position, here, _stairsMeters),
    );
    final foot = _footHpa;
    if (foot != null && pressureHpa >= foot - _backDownHpa) {
      reset();
      return foot;
    }
    final lowestPlaceHpa = _recent
        .map((sample) => sample.hpa)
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

  static bool _isBeyond(LatLng? from, LatLng? here, double meters) =>
      from != null &&
      here != null &&
      geo.measureDistanceMeters(
            from.latitude,
            from.longitude,
            here.latitude,
            here.longitude,
          ) >=
          meters;
}
