/// 정확한 위치가 목적지 반경 안에 연속해서 들어오면 도착으로 판정한다.
class ArrivalDetector {
  static const _nearMeters = 40;
  static const _requiredCount = 3;
  static const _maxAccuracyMeters = 50;

  int _nearCount = 0;
  bool _fired = false;

  /// 목적지까지 거리가 distanceMeters 인 표본을 넣는다. 도착이 막 확정되면 true.
  /// 한 번 true 를 준 뒤에는 reset 을 부르기 전까지 다시 주지 않는다.
  bool update(double distanceMeters, double accuracyMeters) {
    if (_fired || accuracyMeters > _maxAccuracyMeters) return false;
    if (distanceMeters > _nearMeters) {
      _nearCount = 0;
      return false;
    }
    _nearCount++;
    if (_nearCount < _requiredCount) return false;
    _fired = true;
    return true;
  }

  /// 셈과 확정을 지운다. 구간이 바뀌거나 갈아 끼웠을 때 부른다.
  void reset() {
    _nearCount = 0;
    _fired = false;
  }
}
