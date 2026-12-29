import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/geometry.dart';
import 'package:seoul_route/guide/deviation/transit_deviation.dart';

// 합성 좌표. 위도 37.5 에서 경도 0.001도 ≈ 88m, 위도 0.001도 ≈ 111m.
const _boardLatitude = 37.5, _boardLongitude = 127.0;
const _alightLatitude = 37.5, _alightLongitude = 127.05; // 탑승역에서 동쪽으로 약 4.4km
const _stepLongitudeDegrees = 0.000085; // 경도 약 7.5m — 6초마다면 1.25m/s 걸음
const _metersPerLongitude = 88220.0;

final _start = DateTime(2026, 11, 4, 14);

class _Feed {
  _Feed() {
    detector.start(
      boardLatitude: _boardLatitude,
      boardLongitude: _boardLongitude,
      at: _start,
    );
  }

  final detector = TransitDeviationDetector();

  /// pathMeters 를 주지 않으면 계획 경로 위(0m)로 본다.
  TransitDeviation updateAt(
    int seconds,
    double latitude,
    double longitude, {
    double accuracyMeters = 5,
    double pathMeters = 0,
    bool riding = false,
    bool watchWalk = true,
  }) => detector.update(
    latitude: latitude,
    longitude: longitude,
    accuracyMeters: accuracyMeters,
    at: _start.add(Duration(seconds: seconds)),
    pathMeters: pathMeters,
    boardMeters: measureDistanceMeters(
      latitude,
      longitude,
      _boardLatitude,
      _boardLongitude,
    ),
    alightMeters: measureDistanceMeters(
      latitude,
      longitude,
      _alightLatitude,
      _alightLongitude,
    ),
    riding: riding,
    watchWalk: watchWalk,
  );

  /// startSeconds 초부터 6초마다 동쪽으로 걷는 표본 count 개. 각 결과를 돌려준다.
  List<TransitDeviation> walk(
    int startSeconds,
    int count, {
    double originLongitude = 127.02,
    double accuracyMeters = 5,
    bool riding = false,
    bool watchWalk = true,
  }) => [
    for (var i = 0; i < count; i++)
      updateAt(
        startSeconds + i * 6,
        37.5,
        originLongitude + i * _stepLongitudeDegrees,
        accuracyMeters: accuracyMeters,
        riding: riding,
        watchWalk: watchWalk,
      ),
  ];

  /// 0초부터 gapSeconds 초마다 같은 자리(경도 127.02)에 서 있는 표본을 untilSeconds 초까지.
  List<TransitDeviation> stand(
    int untilSeconds,
    int gapSeconds, {
    double accuracyMeters = 5,
  }) => [
    for (var seconds = 0; seconds <= untilSeconds; seconds += gapSeconds)
      updateAt(seconds, 37.5, 127.02, accuracyMeters: accuracyMeters),
  ];

  /// startSeconds 초 뒤부터 6초마다, 서 있던 자리에서 동쪽으로 movedMeters 만큼 간 표본.
  List<TransitDeviation> depart(int startSeconds, List<double> movedMeters) => [
    for (var j = 0; j < movedMeters.length; j++)
      updateAt(
        startSeconds + (j + 1) * 6,
        37.5,
        127.02 + movedMeters[j] / _metersPerLongitude,
      ),
  ];

  /// startSeconds 초 뒤부터 2초마다 40초 동안, 서 있던 자리에서 0.5m/s² 로 출발하는 표본.
  List<TransitDeviation> accelerate(
    int startSeconds, {
    required double accuracyMeters,
  }) => [
    for (var seconds = 2; seconds <= 40; seconds += 2)
      updateAt(
        startSeconds + seconds,
        37.5,
        127.02 + 0.25 * seconds * seconds / _metersPerLongitude,
        accuracyMeters: accuracyMeters,
      ),
  ];

  /// 0초부터 2초마다 동쪽으로 2.5m(1.25m/s) 걷는 표본을 120초까지.
  List<TransitDeviation> walkEveryTwoSeconds() => [
    for (var i = 0; i <= 60; i++)
      updateAt(i * 2, 37.5, 127.02 + i * 2.5 / _metersPerLongitude),
  ];

  /// 6초마다 북쪽으로 약 7.8m(1.3m/s) 걸어 계획 경로에서 멀어지는 표본 count 개.
  List<TransitDeviation> walkAwayNorth(int count) => [
    for (var i = 1; i <= count; i++)
      updateAt(
        i * 6,
        37.5 + i * 0.00007,
        127.02,
        pathMeters: i * 7.8,
        watchWalk: false,
      ),
  ];
}

void main() {
  _registerUpdateTests();
}

void _registerUpdateTests() {
  group('TransitDeviationDetector update', () {
    _registerWalkedAwayTests();
    _registerWalkingExclusionTests();
    _registerOffPathTests();
    _registerRestartCountTests();
    _registerMissingBoardingStationTests();
    _registerReferenceTests();
  });
}

void _registerWalkedAwayTests() {
  test('walking 60 seconds and 100m beyond 400m of both stations '
      'returns walkedAway', () {
    // 지하철 바로 위 큰길을 걸어도(경로선 위) 판정한다. 100m 를 넘는 것은 15번째 표본(84초, 105m).
    final got = _Feed().walk(0, 15);
    expect(got.sublist(0, 14), everyElement(TransitDeviation.none));
    expect(got[14], TransitDeviation.walkedAway);
  });

  test('standing a minute on an elevated platform then departing '
      'returns none', () {
    final feed = _Feed();
    // 정차 60초 뒤 6초마다 5·10·20·35·50m 로 빨라진다. 시작점에서 걷는 속도 이하라 걸음 검사가 없으면 90초에 판정된다.
    expect(feed.stand(60, 6), everyElement(TransitDeviation.none));
    expect(
      feed.depart(60, [5, 15, 35, 70, 120]),
      everyElement(TransitDeviation.none),
    );
  });

  test('with samples every 2 seconds from a train departing at 0.5m/s² '
      'returns none', () {
    final feed = _Feed();
    expect(
      feed.stand(60, 2, accuracyMeters: 8),
      everyElement(TransitDeviation.none),
    );
    expect(
      feed.accelerate(60, accuracyMeters: 8),
      everyElement(TransitDeviation.none),
    );
  });

  test('with samples every 2 seconds from a walker returns walkedAway', () {
    expect(
      _Feed().walkEveryTwoSeconds(),
      contains(TransitDeviation.walkedAway),
    );
  });
}

void _registerWalkingExclusionTests() {
  test('walking within 400m of the boarding station returns none', () {
    expect(
      _Feed().walk(0, 30, originLongitude: 127.0),
      everyElement(TransitDeviation.none),
    );
  });

  test('walking within 400m of the planned alighting station '
      'returns none', () {
    expect(
      _Feed().walk(0, 30, originLongitude: 127.046),
      everyElement(TransitDeviation.none),
    );
  });

  test('walking while riding returns none', () {
    expect(
      _Feed().walk(0, 30, riding: true),
      everyElement(TransitDeviation.none),
    );
  });

  test('walking with accuracy over 8m returns none', () {
    expect(
      _Feed().walk(0, 30, accuracyMeters: 9),
      everyElement(TransitDeviation.none),
    );
  });

  test('walking with watchWalk false returns none', () {
    expect(
      _Feed().walk(0, 30, watchWalk: false),
      everyElement(TransitDeviation.none),
    );
  });
}

void _registerOffPathTests() {
  test('with two samples in a row over 400m off the path at train speed '
      'returns otherTrain', () {
    final feed = _Feed();
    expect(
      feed.updateAt(60, 37.5, 127.01, accuracyMeters: 15),
      TransitDeviation.none,
    ); // 계획 경로 위
    // 2분 뒤 북동쪽 1.2km 역, 경로에서 600m. 같은 역에서 6초 뒤 한 번 더 찍히면 판정한다.
    expect(
      feed.updateAt(180, 37.507, 127.02, accuracyMeters: 15, pathMeters: 600),
      TransitDeviation.none,
    );
    expect(
      feed.updateAt(186, 37.507, 127.02, accuracyMeters: 15, pathMeters: 600),
      TransitDeviation.otherTrain,
    );
  });

  test('walking over 400m off the path returns none', () {
    final feed = _Feed();
    expect(
      feed.updateAt(0, 37.5, 127.02, watchWalk: false),
      TransitDeviation.none,
    );
    expect(feed.walkAwayNorth(80), everyElement(TransitDeviation.none));
  });
}

void _registerRestartCountTests() {
  test('with an on-path sample between off-path samples '
      'restarts the count', () {
    final feed = _Feed();
    expect(
      feed.updateAt(60, 37.5, 127.01, accuracyMeters: 15),
      TransitDeviation.none,
    );
    expect(
      feed.updateAt(180, 37.507, 127.02, accuracyMeters: 15, pathMeters: 600),
      TransitDeviation.none,
    );
    // 지난 역 자리가 다시 찍히는 튐
    expect(
      feed.updateAt(186, 37.5, 127.01, accuracyMeters: 20),
      TransitDeviation.none,
    );
    expect(
      feed.updateAt(300, 37.507, 127.03, accuracyMeters: 15, pathMeters: 600),
      TransitDeviation.none,
    );
  });
}

void _registerMissingBoardingStationTests() {
  test('started without a boarding station '
      'uses the first reliable sample as the reference', () {
    final freshDetector = TransitDeviationDetector()..start(at: _start);
    TransitDeviation updateOffPath(
      int seconds,
      double longitude, {
      double accuracyMeters = 20,
    }) => freshDetector.update(
      latitude: 37.507,
      longitude: longitude,
      accuracyMeters: accuracyMeters,
      at: _start.add(Duration(seconds: seconds)),
      pathMeters: 600,
      boardMeters: 1950,
      alightMeters: 2700,
      riding: false,
      watchWalk: false,
    );
    expect(
      updateOffPath(1, 126.9, accuracyMeters: 51),
      TransitDeviation.none,
    ); // 정확도가 나쁜 표본은 기준점이 되지 않는다
    expect(updateOffPath(2, 127.02), TransitDeviation.none); // 기준점
    expect(updateOffPath(4, 127.02), TransitDeviation.none); // 그 자리에 있으면 세지 않는다
    expect(updateOffPath(120, 127.02), TransitDeviation.none);
    // 3분 뒤 같은 줄 동쪽 1.8km(계획 경로에서 600m) — 열차 속도
    expect(updateOffPath(180, 127.04), TransitDeviation.none);
    expect(updateOffPath(186, 127.04), TransitDeviation.otherTrain);
  });
}

void _registerReferenceTests() {
  test('with samples jittering within their accuracy around the reference '
      'returns none', () {
    final freshDetector = TransitDeviationDetector()..start(at: _start);
    TransitDeviation updateOffPath(int seconds, double longitude) =>
        freshDetector.update(
          latitude: 37.507,
          longitude: longitude,
          accuracyMeters: 20,
          at: _start.add(Duration(seconds: seconds)),
          pathMeters: 600,
          boardMeters: 1950,
          alightMeters: 2700,
          riding: false,
          watchWalk: false,
        );
    expect(updateOffPath(0, 127.02), TransitDeviation.none); // 기준점
    // 2초·4초 뒤 30m 옆(정확도 합 40m 안) — 오차를 빼지 않으면 15·7.5m/s 로 두 번 센다
    expect(updateOffPath(2, 127.02034), TransitDeviation.none);
    expect(updateOffPath(4, 127.02034), TransitDeviation.none);
  });

  test('with no on-path sample measures from the boarding station '
      'at the start time', () {
    final feed = _Feed();
    // 들어온 지 3분 뒤 탑승역에서 1.9km — 열차 속도
    expect(
      feed.updateAt(180, 37.507, 127.02, accuracyMeters: 20, pathMeters: 600),
      TransitDeviation.none,
    );
    expect(
      feed.updateAt(186, 37.507, 127.02, accuracyMeters: 20, pathMeters: 600),
      TransitDeviation.otherTrain,
    );
  });
}
