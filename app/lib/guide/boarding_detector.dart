import 'geo.dart' as geo;
import 'transit_deviation.dart';

/// 지하철·철도를 타러 가는 도보 구간에서 다음 구간의 열차를 이미 타고 가는지 위치로 판정한다(역 안·열차 안에서 안내를
/// 시작했거나 계획한 출입구를 거치지 않고 탄 경우).
///
/// 믿을 만한 표본(_maxAccuracyMeters 이하)이 다음 구간 경로선 _onLineMeters 안에서 탑승역을 경로선을 따라 _clearMeters 넘게 지난 자리면
/// 후보다. 후보가 기준점에서 위치 오차(두 표본 정확도 합)를 빼고도 평균 _trainMetersPerSecond 넘게 왔으면 한 번 세고, _requiredHits 번 이어지면
/// 판정한다. 기준점은 후보가 아닌 마지막 표본이고, 없으면 첫 표본이다. 걸어서는 그 속도로 탑승역을 지나갈 수 없다.
///
/// 임계값 출처·재보정: 정확도·속도·연속 횟수는 다른 열차 판정(TransitDeviationDetector 의 초기값)과 같은 값을
/// 쓰고 그쪽과 함께 재보정한다. _onLineMeters 는 운영 안내 궤적에서 지하철 탑승 중 정확도 50m 이하 표본이 계획
/// 경로선에서 떨어진 최대 거리에 여유를 더한 값이다. 궤적이 모이면 재보정하고 _maxAccuracyMeters 를 바꿀 때도 다시 잰다.
/// _clearMeters 는 내려서 걷기 판정의 역 반경(400m)을 경로선 위 거리로 쓴 값이다 — gtfs pathways 는 출입구를 350m 안의
/// 가장 가까운 승강장과 짝짓고 500m 안 승강장까지 이으므로, 탑승역에서 경로선을 따라 400m 넘게 떨어진 출입구도 있을 수
/// 있다. 그런 자리를 걷는 사람은 속도 검사로 거른다.
class BoardingDetector {
  static const _maxAccuracyMeters =
      TransitDeviationDetector.trainAccuracyMeters;
  static const _onLineMeters = 100.0;
  static const _clearMeters = TransitDeviationDetector.stopClearMeters;
  static const _trainMetersPerSecond =
      TransitDeviationDetector.trainMetersPerSecond;
  static const _requiredHits = TransitDeviationDetector.trainHits;

  DateTime? _referenceAt;
  double _referenceLatitude = 0,
      _referenceLongitude = 0,
      _referenceAccuracy = 0;
  int _hits = 0;

  /// 표본 하나를 넣는다. lineMeters·alongMeters 는 다음 구간 경로선까지 거리와 그 경로선 위 진행 거리. 판정이 나면 true.
  bool update({
    required double latitude,
    required double longitude,
    required double accuracyMeters,
    required DateTime at,
    required double lineMeters,
    required double alongMeters,
  }) {
    if (accuracyMeters > _maxAccuracyMeters) return false;
    final referenceAt = _referenceAt;
    if (lineMeters > _onLineMeters ||
        alongMeters <= _clearMeters ||
        referenceAt == null) {
      _referenceAt = at;
      _referenceLatitude = latitude;
      _referenceLongitude = longitude;
      _referenceAccuracy = accuracyMeters;
      _hits = 0;
      return false;
    }
    final seconds = at.difference(referenceAt).inMilliseconds / 1000;
    final moved =
        geo.measureDistanceMeters(
          _referenceLatitude,
          _referenceLongitude,
          latitude,
          longitude,
        ) -
        (_referenceAccuracy + accuracyMeters);
    if (seconds <= 0 || moved <= _trainMetersPerSecond * seconds) {
      _hits = 0;
      return false;
    }
    return ++_hits >= _requiredHits;
  }

  /// 구간이 바뀌었을 때 기준점과 셈을 지운다.
  void reset() {
    _referenceAt = null;
    _hits = 0;
  }
}
