import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/deviation/bike_return.dart';

final start = DateTime(2026, 9, 30, 9);

// 위도 0.00001도 ≈ 1.1m. 계획 대여소·경로선에서 충분히 떨어진 자리에서 북쪽으로 걷는다.
void main() {
  _registerWalkAwayTests();
  _registerFastSampleTests();
  _registerMovementThresholdTests();
  _registerJumpAndAccuracyTests();
}

bool feed(
  BikeReturnDetector detector,
  int seconds, {
  double latitude = 37.5,
  double speed = 1.2,
  double stationMeters = 400,
  double routeMeters = 180,
  double accuracy = 8,
}) => detector.update(
  latitude: latitude,
  longitude: 127.0,
  stationMeters: stationMeters,
  routeMeters: routeMeters,
  speedMetersPerSecond: speed,
  accuracyMeters: accuracy,
  at: start.add(Duration(seconds: seconds)),
);

/// fromSeconds 부터 untilSeconds 초까지 2초마다 북쪽으로 실제 metersPerSecond 로 움직이는 표본을 넣고 각 결과를 돌려준다(위치는 0초 기준).
/// speed 는 보고 속도.
List<bool> walk(
  BikeReturnDetector detector,
  int untilSeconds, {
  int fromSeconds = 0,
  double metersPerSecond = 1.2,
  double speed = 1.2,
  double stationMeters = 400,
  double routeMeters = 180,
}) => [
  for (var seconds = fromSeconds; seconds <= untilSeconds; seconds += 2)
    feed(
      detector,
      seconds,
      latitude: 37.5 + seconds * metersPerSecond / 111195,
      speed: speed,
      stationMeters: stationMeters,
      routeMeters: routeMeters,
    ),
];

/// 0초부터 untilSeconds 초까지 2초마다 같은 자리에 서 있는 표본(보고 속도 0).
List<bool> stand(BikeReturnDetector detector, int untilSeconds) => [
  for (var seconds = 0; seconds <= untilSeconds; seconds += 2)
    feed(detector, seconds, speed: 0),
];

void _registerWalkAwayTests() {
  test('BikeReturnDetector update walking 90 seconds away from station and '
      'route returns true once', () {
    final detector = BikeReturnDetector();
    expect(walk(detector, 88), everyElement(isFalse));
    expect(walk(detector, 92, fromSeconds: 90), [
      true,
      false,
    ]); // 판정 뒤에는 창을 새로 시작한다
  });

  test('BikeReturnDetector update within 150m of the planned station '
      'returns false', () {
    expect(
      walk(BikeReturnDetector(), 120, stationMeters: 149),
      everyElement(isFalse),
    );
  });

  test('BikeReturnDetector update within 60m of the planned route '
      'returns false', () {
    expect(
      walk(BikeReturnDetector(), 120, routeMeters: 59),
      everyElement(isFalse),
    );
  });
}

void _registerFastSampleTests() {
  test('BikeReturnDetector update with four samples over walking speed '
      'keeps the window', () {
    final detector = BikeReturnDetector();
    walk(detector, 80);
    walk(detector, 88, fromSeconds: 82, speed: 2.0);
    expect(walk(detector, 90, fromSeconds: 90), [true]);
  });

  test('BikeReturnDetector update with five samples over walking speed '
      'restarts the window', () {
    final detector = BikeReturnDetector();
    walk(detector, 80);
    expect(
      walk(detector, 90, fromSeconds: 82, speed: 2.0),
      everyElement(isFalse),
    );
    expect(walk(detector, 180, fromSeconds: 92), everyElement(isFalse));
    expect(walk(detector, 182, fromSeconds: 182), [true]);
  });
}

void _registerMovementThresholdTests() {
  test(
    'BikeReturnDetector update moving faster than walking with unknown speed '
    'returns false',
    () {
      expect(
        walk(BikeReturnDetector(), 180, metersPerSecond: 2.0, speed: 0),
        everyElement(isFalse),
      );
    },
  );

  test('BikeReturnDetector update moving under 60m returns false', () {
    expect(stand(BikeReturnDetector(), 120), everyElement(isFalse));
  });
}

void _registerJumpAndAccuracyTests() {
  test('BikeReturnDetector update with a jump beyond walking distance '
      'restarts the window', () {
    final detector = BikeReturnDetector();
    feed(detector, 0);
    expect(feed(detector, 2, latitude: 37.5009, speed: 0), isFalse); // 2초에 100m
    expect(
      walk(detector, 92, fromSeconds: 4),
      everyElement(isFalse),
    ); // 창이 4초에 새로 시작된다
    expect(walk(detector, 94, fromSeconds: 94), [true]);
  });

  test('BikeReturnDetector update with accuracy over 50m keeps the window', () {
    final detector = BikeReturnDetector();
    walk(detector, 60);
    expect(feed(detector, 62, stationMeters: 10, accuracy: 51), isFalse);
    expect(walk(detector, 90, fromSeconds: 90), [true]);
  });
}
