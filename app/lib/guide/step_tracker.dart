import 'package:latlong2/latlong.dart';

import '../models/leg_detail.dart';
import 'geo.dart';

/// 도보·자전거 구간 안에서 "지금 몇 번째 안내 단계인가"를 정한다. 단계 i 의 선분은 steps[i] 시작점에서
/// steps[i+1] 시작점까지(마지막 단계는 구간 끝점까지)다. 단계는 앞으로만 간다.
class StepTracker {
  StepTracker(this.steps, {required this.endLat, required this.endLon});

  final List<WalkStep> steps;
  final double endLat;
  final double endLon;
  int index = 0;

  // 모퉁이에 닿거나 다음 선분으로 이동하면 안내 단계를 넘긴다.
  static const cornerMeters = 15.0;
  static const onSegmentMeters = 20.0;
  static const offSegmentMeters = 40.0;
  static const maxAccuracyMeters = 50.0;

  bool get isEmpty => steps.isEmpty;

  /// 위치를 넣고 단계가 바뀌었으면 true. 오차가 큰 표본은 무시한다.
  bool update(double lat, double lon, {double accuracyMeters = 0}) {
    if (steps.length < 2 || accuracyMeters > maxAccuracyMeters) return false;
    final before = index;
    var moved = true;
    while (moved) {
      moved = false;
      while (index + 1 < steps.length &&
          distanceMeters(
                lat,
                lon,
                steps[index + 1].lat,
                steps[index + 1].lon,
              ) <=
              cornerMeters) {
        index++;
        moved = true;
      }
      // 모퉁이를 못 잡고 지나쳤을 때: 현재 단계 선분에서 벗어났고 뒤 단계 선분 위면 그 단계로 건너뛴다.
      if (!moved && _segmentDist(lat, lon, index) >= offSegmentMeters) {
        for (var j = index + 1; j < steps.length; j++) {
          if (_segmentDist(lat, lon, j) <= onSegmentMeters) {
            index = j;
            moved = true;
            break;
          }
        }
      }
    }
    return index != before;
  }

  /// 현재 단계가 끝나는 지점(다음 모퉁이, 마지막이면 구간 끝)까지 남은 거리. 단계 길이를 넘지 않게 자른다.
  double remainMeters(double lat, double lon) {
    if (steps.isEmpty) return 0;
    final end = _segmentEnd(index);
    final d = distanceMeters(lat, lon, end.latitude, end.longitude);
    final len = steps[index].distanceMeters;
    return len > 0 && d > len ? len : d;
  }

  LatLng _segmentEnd(int i) => i + 1 < steps.length
      ? LatLng(steps[i + 1].lat, steps[i + 1].lon)
      : LatLng(endLat, endLon);

  double _segmentDist(double lat, double lon, int i) {
    final end = _segmentEnd(i);
    return projectOnPolyline(lat, lon, [
      LatLng(steps[i].lat, steps[i].lon),
      end,
    ]).distanceMeters;
  }
}
