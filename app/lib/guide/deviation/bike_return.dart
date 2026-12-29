import '../../geometry.dart';

/// 따릉이 구간에서 "계획과 다른 대여소에 반납하고 걷기 시작했다"를 위치만으로 판정한다.
/// 폰 활동 인식은 자전거를 준다는 보장이 없어 쓰지 않는다.
/// 판정 조건과 임계값의 근거는 docs/guide-navigation.md "다른 대여소에 반납" 에 있다.
class BikeReturnDetector {
  /// 계획 반납 대여소에 이보다 가까이 왔으면 계획대로 반납하는 중이다.
  static const _awayFromStationMeters = 150.0;

  /// 계획 경로선 위를 느리게 가는 것은 자전거를 끌고 가는 것일 수 있다(한강 다리 보도).
  static const _offRouteMeters = 60.0;
  static const _walkMetersPerSecond = 1.8;

  /// 걷는 표본도 제공자가 계산한 속도가 튀므로(에뮬레이터 실측) 초과 표본이 이만큼 이어져야 창을 지운다.
  static const _requiredFastCount = 5;
  static const _maxAccuracyMeters = 50.0;
  static const _minMovedMeters = 60.0;

  /// 걷는 속도로 갈 수 있는 거리에 더하는 위치 튐 여유.
  static const _jitterMeters = 30.0;
  static const _minDuration = Duration(seconds: 90);

  DateTime? _since;
  double _originLatitude = 0, _originLongitude = 0;
  int _fastCount = 0;

  /// stationMeters 는 계획 반납 대여소까지, routeMeters 는 계획 경로선까지 거리. 조건이 깨지면 창을 지우고, 정확도가 나쁜
  /// 표본은 창을 건드리지 않는다. 속도 0 은 제공자가 모르는 것일 수 있어, 창 시작점부터의 평균 속도로도 거른다.
  bool update({
    required double latitude,
    required double longitude,
    required double stationMeters,
    required double routeMeters,
    required double speedMetersPerSecond,
    required double accuracyMeters,
    required DateTime at,
  }) {
    if (accuracyMeters > _maxAccuracyMeters) return false;
    _fastCount = speedMetersPerSecond > _walkMetersPerSecond
        ? _fastCount + 1
        : 0;
    if (stationMeters < _awayFromStationMeters ||
        routeMeters < _offRouteMeters ||
        _fastCount >= _requiredFastCount) {
      reset();
      return false;
    }
    final since = _since;
    if (since == null) {
      _since = at;
      _originLatitude = latitude;
      _originLongitude = longitude;
      return false;
    }
    final elapsed = at.difference(since);
    final movedMeters = measureDistanceMeters(
      _originLatitude,
      _originLongitude,
      latitude,
      longitude,
    );
    if (movedMeters >
        _walkMetersPerSecond * elapsed.inSeconds + _jitterMeters) {
      reset();
      return false;
    }
    if (elapsed < _minDuration ||
        movedMeters < _minMovedMeters ||
        movedMeters > _walkMetersPerSecond * elapsed.inSeconds) {
      return false;
    }
    reset();
    return true;
  }

  void reset() {
    _since = null;
    _fastCount = 0;
  }
}
