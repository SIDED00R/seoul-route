/// 도보 위치가 경로선에서 60m 이상 벗어난 상태로 5회 이어지면 이탈로 판정한다.
/// 정확도 50m 초과 표본은 무시한다.
class OffRouteDetector {
  OffRouteDetector({this.requiredCount = 5});

  static const _awayMeters = 60.0;
  static const _maxAccuracyMeters = 50.0;

  final int requiredCount;

  int _awayCount = 0;
  bool _fired = false;

  /// 경로선까지 거리가 distanceMeters 인 표본을 넣는다. 이탈이 막 확정되면 true.
  /// 확정 뒤에는 경로로 돌아오거나 reset 을 부르기 전까지 다시 true 를 주지 않는다.
  bool update(double distanceMeters, double accuracyMeters) {
    if (accuracyMeters > _maxAccuracyMeters) return false;
    if (distanceMeters < _awayMeters) {
      _awayCount = 0;
      _fired = false;
      return false;
    }
    _awayCount++;
    if (_fired || _awayCount < requiredCount) return false;
    _fired = true;
    return true;
  }

  /// 구간이 바뀌거나 경로를 갈아 끼웠을 때 셈을 지운다.
  void reset() {
    _awayCount = 0;
    _fired = false;
  }
}
