import 'geo.dart' as geo;
import 'transit_deviation.dart';

/// 지하철·철도를 타러 가는 도보 구간에서 다음 구간의 열차를 이미 타고 가는지 위치로 판정한다(역 안·열차 안에서 안내를
/// 시작했거나 계획한 출입구를 거치지 않고 탄 경우).
///
/// 믿을 만한 표본(maxAccuracyMeters 이하)이 다음 구간 경로선 onLineMeters 안에서 탑승역을 경로선을 따라 clearMeters 넘게 지난 자리면
/// 후보다. 후보가 기준점에서 위치 오차(두 표본 정확도 합)를 빼고도 평균 trainMps 넘게 왔으면 한 번 세고, hits 번 이어지면
/// 판정한다. 기준점은 후보가 아닌 마지막 표본이고, 없으면 첫 표본이다. 걸어서는 그 속도로 탑승역을 지나갈 수 없다.
///
/// 임계값 출처·재보정: 정확도·속도·연속 횟수는 다른 열차 판정(TransitDeviationDetector, 2026-11-04 초기값)과 같은 값을
/// 쓰고 그쪽과 함께 재보정한다. onLineMeters 는 2026-11-28 운영 안내 궤적에서 지하철 탑승 중 정확도 50m 이하 표본이 계획
/// 경로선에서 최대 69m 였던 것에 여유를 더한 값이다. 궤적이 모이면 재보정하고 maxAccuracyMeters 를 바꿀 때도 다시 잰다.
/// clearMeters 는 내려서 걷기 판정의 역 반경(400m)을 경로선 위 거리로 쓴 값이다 — gtfs pathways 는 출입구를 350m 안의
/// 가장 가까운 승강장과 짝짓고 500m 안 승강장까지 이으므로, 탑승역에서 경로선을 따라 400m 넘게 떨어진 출입구도 있을 수
/// 있다. 그런 자리를 걷는 사람은 속도 검사로 거른다.
class BoardingDetector {
  static const maxAccuracyMeters = TransitDeviationDetector.trainAccuracyMeters;
  static const onLineMeters = 100.0;
  static const clearMeters = TransitDeviationDetector.stopClearMeters;
  static const trainMps = TransitDeviationDetector.trainMps;
  static const hits = TransitDeviationDetector.trainHits;

  DateTime? _refAt;
  double _refLat = 0, _refLon = 0, _refAcc = 0;
  int _hits = 0;

  /// 표본 하나를 넣는다. lineMeters·alongMeters 는 다음 구간 경로선까지 거리와 그 경로선 위 진행 거리. 판정이 나면 true.
  bool update({
    required double lat,
    required double lon,
    required double accuracyMeters,
    required DateTime at,
    required double lineMeters,
    required double alongMeters,
  }) {
    if (accuracyMeters > maxAccuracyMeters) return false;
    final refAt = _refAt;
    if (lineMeters > onLineMeters ||
        alongMeters <= clearMeters ||
        refAt == null) {
      _refAt = at;
      _refLat = lat;
      _refLon = lon;
      _refAcc = accuracyMeters;
      _hits = 0;
      return false;
    }
    final seconds = at.difference(refAt).inMilliseconds / 1000;
    final moved =
        geo.distanceMeters(_refLat, _refLon, lat, lon) -
        (_refAcc + accuracyMeters);
    if (seconds <= 0 || moved <= trainMps * seconds) {
      _hits = 0;
      return false;
    }
    return ++_hits >= hits;
  }

  /// 구간이 바뀌었을 때 기준점과 셈을 지운다.
  void reset() {
    _refAt = null;
    _hits = 0;
  }
}
