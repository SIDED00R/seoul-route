import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/sensing/vehicle_motion.dart';

/// (초, 북쪽으로 간 m, 정확도 m) 표본을 차례로 넣은 판정들.
List<bool> _detect(List<(int, double, double)> samples) {
  final detector = VehicleMotionDetector();
  return [
    for (final (seconds, northMeters, accuracyMeters) in samples)
      detector.update(
        latitude: 37 + northMeters / 111195,
        longitude: 127,
        accuracyMeters: accuracyMeters,
        at: DateTime.utc(2026, 9, 15, 5).add(Duration(seconds: seconds)),
      ),
  ];
}

void main() {
  test('VehicleMotionDetector update with two fast moves in a row is true', () {
    expect(_detect([(0, 0, 10), (20, 250, 10), (40, 500, 10)]), [
      false,
      false,
      true,
    ]);
  });

  test('VehicleMotionDetector update with a jump that comes back is false', () {
    expect(
      _detect([(0, 0, 10), (20, 600, 10), (40, 0, 10)]),
      everyElement(isFalse),
    );
  });

  // 지하에서는 위치가 튀는 만큼 정확도 값도 크다. 오차를 빼지 않으면 걷는 사람도 탈것이 된다.
  test('VehicleMotionDetector update with moves within the accuracy error '
      'is false', () {
    expect(
      _detect([(0, 0, 90), (20, 250, 90), (40, 500, 90)]),
      everyElement(isFalse),
    );
  });
}
