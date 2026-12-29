import '../../geometry.dart';
import 'train_movement.dart';

/// 지하철·철도를 타러 가는 도보 구간에서 다음 구간의 열차를 이미 타고 가는지 위치로 판정한다(역 안·열차 안에서 안내를
/// 시작했거나 계획한 출입구를 거치지 않고 탄 경우). 걸어서는 열차 속도로 탑승역을 지나갈 수 없다는 점을 쓴다.
/// 판정 조건은 docs/guide-navigation.md "구간 진행" 에 있다.
class BoardingDetector {
  /// 탑승 중 표본이 계획 경로선에서 떨어진 최대 거리(실측)에 여유를 더한 값. trainAccuracyMeters 를 바꾸면 다시 잰다.
  static const _onLineMeters = 100.0;

  /// 속도를 재는 기준점. 아직 경로선 위로 탑승역을 지나지 않은 마지막 표본이고, 없으면 첫 표본이다.
  DateTime? _referenceAt;
  double _referenceLatitude = 0,
      _referenceLongitude = 0,
      _referenceAccuracyMeters = 0;
  int _trainFixCount = 0;

  /// 표본 하나를 넣는다. lineMeters·alongMeters 는 다음 구간 경로선까지 거리와 그 경로선 위 진행 거리. 판정이 나면 true.
  /// 역 출입구가 탑승역에서 stopClearMeters 보다 멀 수도 있어 속도도 함께 본다.
  bool update({
    required double latitude,
    required double longitude,
    required double accuracyMeters,
    required DateTime at,
    required double lineMeters,
    required double alongMeters,
  }) {
    if (accuracyMeters > trainAccuracyMeters) return false;
    final referenceAt = _referenceAt;
    if (lineMeters > _onLineMeters ||
        alongMeters <= stopClearMeters ||
        referenceAt == null) {
      _referenceAt = at;
      _referenceLatitude = latitude;
      _referenceLongitude = longitude;
      _referenceAccuracyMeters = accuracyMeters;
      _trainFixCount = 0;
      return false;
    }
    final seconds = at.difference(referenceAt).inMilliseconds / 1000;
    final movedMeters =
        measureDistanceMeters(
          _referenceLatitude,
          _referenceLongitude,
          latitude,
          longitude,
        ) -
        (_referenceAccuracyMeters + accuracyMeters);
    if (seconds <= 0 || movedMeters <= trainMetersPerSecond * seconds) {
      _trainFixCount = 0;
      return false;
    }
    return ++_trainFixCount >= requiredTrainFixCount;
  }

  /// 구간이 바뀌었을 때 기준점과 셈을 지운다.
  void reset() {
    _referenceAt = null;
    _trainFixCount = 0;
  }
}
