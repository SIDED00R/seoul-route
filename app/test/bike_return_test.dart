import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/bike_return.dart';

// 위도 0.00001도 ≈ 1.1m. 계획 대여소·경로선에서 충분히 떨어진 자리에서 북쪽으로 걷는다.
void main() {
  final t0 = DateTime(2026, 9, 30, 9);

  bool feed(
    BikeReturnDetector d,
    int sec, {
    double lat = 37.5,
    double speed = 1.2,
    double stationMeters = 400,
    double routeMeters = 180,
    double acc = 8,
  }) => d.update(
    lat: lat,
    lon: 127.0,
    stationMeters: stationMeters,
    routeMeters: routeMeters,
    speedMps: speed,
    accuracyMeters: acc,
    at: t0.add(Duration(seconds: sec)),
  );

  /// fromSeconds 부터 untilSeconds 초까지 2초마다 북쪽으로 실제 mps 로 움직이는 표본을 넣고 각 결과를 돌려준다(위치는 0초 기준).
  /// speed 는 보고 속도.
  List<bool> walk(
    BikeReturnDetector d,
    int untilSeconds, {
    int fromSeconds = 0,
    double mps = 1.2,
    double speed = 1.2,
    double stationMeters = 400,
    double routeMeters = 180,
  }) => [
    for (var s = fromSeconds; s <= untilSeconds; s += 2)
      feed(
        d,
        s,
        lat: 37.5 + s * mps / 111195,
        speed: speed,
        stationMeters: stationMeters,
        routeMeters: routeMeters,
      ),
  ];

  /// 0초부터 untilSeconds 초까지 2초마다 같은 자리에 서 있는 표본(보고 속도 0).
  List<bool> stand(BikeReturnDetector d, int untilSeconds) => [
    for (var s = 0; s <= untilSeconds; s += 2) feed(d, s, speed: 0),
  ];

  test('BikeReturnDetector update walking 90 seconds away from station and '
      'route returns true once', () {
    final d = BikeReturnDetector();
    expect(walk(d, 88), everyElement(isFalse));
    expect(walk(d, 92, fromSeconds: 90), [true, false]); // 판정 뒤에는 창을 새로 시작한다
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

  test('BikeReturnDetector update with four samples over walking speed '
      'keeps the window', () {
    final d = BikeReturnDetector();
    walk(d, 80);
    walk(d, 88, fromSeconds: 82, speed: 2.0);
    expect(walk(d, 90, fromSeconds: 90), [true]);
  });

  test('BikeReturnDetector update with five samples over walking speed '
      'restarts the window', () {
    final d = BikeReturnDetector();
    walk(d, 80);
    expect(walk(d, 90, fromSeconds: 82, speed: 2.0), everyElement(isFalse));
    expect(walk(d, 180, fromSeconds: 92), everyElement(isFalse));
    expect(walk(d, 182, fromSeconds: 182), [true]);
  });

  test(
    'BikeReturnDetector update moving faster than walking with unknown speed '
    'returns false',
    () {
      expect(
        walk(BikeReturnDetector(), 180, mps: 2.0, speed: 0),
        everyElement(isFalse),
      );
    },
  );

  test('BikeReturnDetector update moving under 60m returns false', () {
    expect(stand(BikeReturnDetector(), 120), everyElement(isFalse));
  });

  test('BikeReturnDetector update with a jump beyond walking distance '
      'restarts the window', () {
    final d = BikeReturnDetector();
    feed(d, 0);
    expect(feed(d, 2, lat: 37.5009, speed: 0), isFalse); // 2초에 100m
    expect(
      walk(d, 92, fromSeconds: 4),
      everyElement(isFalse),
    ); // 창이 4초에 새로 시작된다
    expect(walk(d, 94, fromSeconds: 94), [true]);
  });

  test('BikeReturnDetector update with accuracy over 50m keeps the window', () {
    final d = BikeReturnDetector();
    walk(d, 60);
    expect(feed(d, 62, stationMeters: 10, acc: 51), isFalse);
    expect(walk(d, 90, fromSeconds: 90), [true]);
  });
}
