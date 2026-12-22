import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';

import 'package:seoul_route/guide/geo.dart';
import 'package:seoul_route/guide/leg_tracker.dart';
import 'package:seoul_route/route/itinerary.dart';

import '../support/polyline_encode.dart';

Leg makeLeg(
  String mode,
  double toLatitude,
  double toLongitude, {
  bool rented = false,
  String polyline = '',
  String start = '',
  String end = '',
  bool inStation = false,
  List<String> nextDepartures = const [],
}) => Leg(
  mode: mode,
  durationSeconds: 60,
  distanceMeters: 100,
  fromName: 'a',
  toName: 'b',
  fromLatitude: 37.5,
  fromLongitude: 127.0,
  toLatitude: toLatitude,
  toLongitude: toLongitude,
  route: '',
  rentedBike: rented,
  transitLeg: mode == 'BUS' || mode == 'SUBWAY',
  polyline: polyline,
  start: start,
  end: end,
  inStation: inStation,
  nextDepartures: nextDepartures,
);

void main() {
  // 위도 1도 ≈ 111,195m. 구간 1 끝 (37.501, 127.0), 구간 2 끝 (37.502, 127.0).
  final legs = [
    makeLeg('WALK', 37.501, 127.0),
    makeLeg('BICYCLE', 37.502, 127.0, rented: true),
    makeLeg('BUS', 37.51, 127.0),
  ];

  _registerAdvanceTests(legs);
  _registerModeTests(legs);
  _registerIndexBoundaryTests(legs);
  _registerGeometryTests();
  _registerNextLegLineTests();
  _registerTimetableHandoffTests();
  _registerWalkBeforeRideTests();
  _registerWalkLineJumpTests();
  _registerWalkLineKeepTests();
}

void _registerAdvanceTests(List<Leg> legs) {
  test(
    'LegTracker update within 40m of the leg end advances to the next leg',
    () {
      final tracker = LegTracker(legs);
      expect(tracker.update(37.5006, 127.0), isFalse); // 끝점에서 44m
      expect(tracker.index, 0);
      expect(tracker.update(37.50065, 127.0), isTrue); // 39m
      expect(tracker.index, 1);
    },
  );
}

void _registerModeTests(List<Leg> legs) {
  test('LegTracker mode on walk, bicycle and bus legs '
      'returns walk, bicycle and transit', () {
    final tracker = LegTracker(legs);
    expect(tracker.mode, 'walk');
    tracker.goToNext();
    expect(tracker.mode, 'bicycle');
    tracker.goToNext();
    expect(tracker.mode, 'transit');
  });
}

void _registerIndexBoundaryTests(List<Leg> legs) {
  test('LegTracker update at the end of the last leg keeps the index', () {
    final tracker = LegTracker(legs);
    tracker.goToNext();
    tracker.goToNext();
    expect(tracker.update(37.51, 127.0), isFalse);
    expect(tracker.index, 2);
  });

  test(
    'LegTracker next and prev beyond either end keep the index in range',
    () {
      final tracker = LegTracker(legs);
      tracker.goToPrevious();
      expect(tracker.index, 0);
      tracker.goToNext();
      tracker.goToNext();
      tracker.goToNext();
      expect(tracker.index, 2);
      tracker.goToPrevious();
      expect(tracker.index, 1);
    },
  );
}

void _registerGeometryTests() {
  test('measureDistanceMeters over 0.001 degree of latitude returns '
      'about 111m', () {
    expect(
      measureDistanceMeters(37.5, 127.0, 37.501, 127.0),
      closeTo(111.2, 0.5),
    );
  });

  test('LegTracker points with and without an encoded polyline '
      'returns the decoded line or the straight line between the ends', () {
    final line = encodePolyline([
      const LatLng(37.5, 127.0),
      const LatLng(37.502, 127.0),
    ]);
    final tracker = LegTracker([
      makeLeg('WALK', 37.502, 127.0, polyline: line),
      makeLeg('WALK', 37.51, 127.0),
    ]);
    expect(tracker.points[0], [
      const LatLng(37.5, 127.0),
      const LatLng(37.502, 127.0),
    ]);
    expect(tracker.points[1], [
      const LatLng(37.5, 127.0),
      const LatLng(37.51, 127.0),
    ]); // 경로선이 없으면 양끝 직선
  });
}

void _registerNextLegLineTests() {
  // 지하 승강장은 끝점 40m 안에 못 들어가므로 다음 구간 경로선 위로 들어오면 넘긴다.
  group('LegTracker update on the next leg line', () {
    // 지하철 구간 끝 = 승강장 (37.500, 127.000). 다음 도보는 거기서 북쪽으로 약 222m.
    final walkLine = encodePolyline([
      const LatLng(37.5, 127.0),
      const LatLng(37.502, 127.0),
    ]);
    List<Leg> makeSubwayThenWalk() => [
      makeLeg('SUBWAY', 37.5, 127.0),
      makeLeg('WALK', 37.502, 127.0, polyline: walkLine),
      makeLeg('WALK', 37.51, 127.0),
    ];

    _registerSubwayLineTests(makeSubwayThenWalk);
    _registerFirstFortyTests();
    _registerGroundLegTests();
  });
}

void _registerSubwayLineTests(List<Leg> Function() makeSubwayThenWalk) {
  test('twice in a row advances on the second sample', () {
    final tracker = LegTracker(makeSubwayThenWalk());
    expect(
      tracker.update(37.5006, 127.0, accuracyMeters: 8),
      isFalse,
    ); // 경로선 위 67m — 한 번으로는 안 넘긴다
    expect(tracker.index, 0);
    expect(tracker.update(37.5006, 127.0, accuracyMeters: 8), isTrue);
    expect(tracker.index, 1);
  });

  test('with accuracy over 50m keeps the leg', () {
    final tracker = LegTracker(makeSubwayThenWalk());
    expect(tracker.update(37.5006, 127.0, accuracyMeters: 51), isFalse);
    expect(tracker.update(37.5006, 127.0, accuracyMeters: 51), isFalse);
    expect(tracker.index, 0);
  });
}

void _registerFirstFortyTests() {
  test('within its first 40m keeps the leg', () {
    // 현재 도보 경로선은 북쪽으로 뻗은 세로선, 다음 구간 경로선은 그 아래를 지나는 가로선이다.
    // 가로선 위에 있어도 얼마 가지 않았으면 아직 그 구간을 타기 시작한 것이 아니다. 경도 0.0001도 ≈ 8.8m.
    final cross = [
      makeLeg(
        'WALK',
        37.5027,
        127.0018,
        polyline: encodePolyline([
          const LatLng(37.5, 127.0018),
          const LatLng(37.5027, 127.0018),
        ]),
      ),
      makeLeg(
        'WALK',
        37.5,
        127.0034,
        polyline: encodePolyline([
          const LatLng(37.5, 127.0),
          const LatLng(37.5, 127.0034),
        ]),
      ),
      makeLeg('WALK', 37.51, 127.0),
    ];
    final early = LegTracker(cross);
    early.update(37.5, 127.0004, accuracyMeters: 8); // 가로선 위 35m — 아직 초입
    early.update(37.5, 127.0004, accuracyMeters: 8);
    expect(early.index, 0);

    final along = LegTracker(cross);
    expect(
      along.update(37.5, 127.0007, accuracyMeters: 8),
      isFalse,
    ); // 62m 진행, 한 번으로는 안 넘긴다
    expect(along.update(37.5, 127.0007, accuracyMeters: 8), isTrue);
    expect(along.index, 1);
  });
}

void _registerGroundLegTests() {
  test('between ground legs advances only when off the current line', () {
    _expectNearLineAdvances();
    _expectParallelLineStays();
  });
}

void _expectNearLineAdvances() {
  // 도보 경로선은 (37.5,127.0)→(37.502,127.0), 다음 자전거 경로선은 그 동쪽 100m 에 나란히 놓인다.
  const eastLongitude = 127.00113; // 위도 37.5 에서 약 100m
  final bikeLine = encodePolyline([
    const LatLng(37.5, eastLongitude),
    const LatLng(37.502, eastLongitude),
  ]);
  final near = LegTracker([
    makeLeg(
      'WALK',
      37.502,
      127.0,
      polyline: encodePolyline([
        const LatLng(37.5, 127.0),
        const LatLng(37.502, 127.0),
      ]),
    ),
    makeLeg('BICYCLE', 37.502, eastLongitude, rented: true, polyline: bikeLine),
    makeLeg('WALK', 37.51, 127.0),
  ]);
  // 자전거 경로선 위이고 도보 경로선에서 100m
  near.update(37.5006, eastLongitude, accuracyMeters: 8);
  near.update(37.5006, eastLongitude, accuracyMeters: 8);
  expect(near.index, 1);
}

void _expectParallelLineStays() {
  final parallel = LegTracker([
    makeLeg(
      'WALK',
      37.502,
      127.0,
      polyline: encodePolyline([
        const LatLng(37.5, 127.0),
        const LatLng(37.502, 127.0),
      ]),
    ),
    makeLeg(
      'BICYCLE',
      37.502,
      127.0003,
      rented: true,
      polyline: encodePolyline([
        const LatLng(37.5, 127.0003),
        const LatLng(37.502, 127.0003),
      ]),
    ),
    makeLeg('WALK', 37.51, 127.0),
  ]);
  // 두 경로선이 27m 옆에 나란히 — 넘기지 않는다
  parallel.update(37.5006, 127.0003, accuracyMeters: 8);
  parallel.update(37.5006, 127.0003, accuracyMeters: 8);
  expect(parallel.index, 0);
}

void _registerTimetableHandoffTests() {
  // 지하에서는 위치가 잡히지 않아 시간표로 구간을 넘긴다.
  group('LegTracker timetable handoff', () {
    // 09:00 도보 → 09:05~09:20 2호선 → 09:20~09:23 역 안 환승 통로 → 09:25~09:28 4호선 → 09:28~ 도보
    DateTime makeTime(int hour, int minute, [int second = 0]) =>
        DateTime(2026, 9, 18, hour, minute, second);
    String formatTimestamp(int hour, int minute) =>
        makeTime(hour, minute).toIso8601String();
    List<Leg> makeRideLegs() => _buildRideLegs(formatTimestamp);

    _registerPlannedEndTests(makeTime, makeRideLegs);
    _registerTickTests(makeTime, makeRideLegs);
    _registerPlatformArrivalTests(makeTime, formatTimestamp, makeRideLegs);
    _registerLatenessShiftTests(makeTime, makeRideLegs);
    _registerPreviousTransitTests(makeTime, makeRideLegs);
  });
}

List<Leg> _buildRideLegs(String Function(int, int) formatTimestamp) => [
  makeLeg(
    'WALK',
    37.501,
    127.0,
    start: formatTimestamp(9, 0),
    end: formatTimestamp(9, 5),
  ),
  makeLeg(
    'SUBWAY',
    37.52,
    127.0,
    start: formatTimestamp(9, 5),
    end: formatTimestamp(9, 20),
    nextDepartures: [formatTimestamp(9, 9), formatTimestamp(9, 13)],
  ),
  makeLeg(
    'WALK',
    37.5201,
    127.0,
    start: formatTimestamp(9, 20),
    end: formatTimestamp(9, 23),
    inStation: true,
  ),
  makeLeg(
    'SUBWAY',
    37.53,
    127.0,
    start: formatTimestamp(9, 25),
    end: formatTimestamp(9, 28),
  ),
  makeLeg(
    'WALK',
    37.531,
    127.0,
    start: formatTimestamp(9, 28),
    end: formatTimestamp(9, 33),
  ),
];

void _registerPlannedEndTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function() makeRideLegs,
) {
  test('tick at the planned end without position advances the leg', () {
    final tracker = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    tracker.goToNext(now: makeTime(9, 4)); // 계획보다 일찍 승강장에 옴 → 계획한 09:05 차를 탄다
    expect(tracker.shift, Duration.zero);
    expect(tracker.tick(makeTime(9, 19, 59)), isFalse);
    expect(tracker.tick(makeTime(9, 20)), isTrue); // 환승 통로
    expect(tracker.index, 2);
    expect(tracker.tick(makeTime(9, 23)), isTrue); // 4호선
    expect(tracker.index, 3);
    expect(tracker.tick(makeTime(9, 27)), isFalse);
    expect(tracker.tick(makeTime(9, 28)), isTrue);
    expect(tracker.index, 4);
    expect(tracker.tick(makeTime(10, 0)), isFalse); // 마지막 구간에 머문다
  });

  test('update with accuracy over 50m past the planned end '
      'advances the leg', () {
    final tracker = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    tracker.goToNext(now: makeTime(9, 4));
    expect(
      tracker.update(37.5, 127.0, accuracyMeters: 51, now: makeTime(9, 19)),
      isFalse,
    );
    expect(
      tracker.update(37.5, 127.0, accuracyMeters: 51, now: makeTime(9, 20, 5)),
      isTrue,
    );
    expect(tracker.index, 2);
  });
}

void _registerTickTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function() makeRideLegs,
) {
  test('tick within 20 seconds of an accurate sample keeps the leg', () {
    final tracker = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    tracker.goToNext(now: makeTime(9, 4));
    // 끝점에서도 다음 경로선에서도 먼 곳의 좋은 표본
    expect(
      tracker.update(37.51, 127.01, accuracyMeters: 8, now: makeTime(9, 20, 5)),
      isFalse,
    );
    expect(tracker.tick(makeTime(9, 20, 24)), isFalse);
    expect(tracker.tick(makeTime(9, 20, 25)), isTrue); // 좋은 위치가 20초 끊기면 지하로 본다
  });

  test('tick past the planned end of a walk leg keeps the leg', () {
    final tracker = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    expect(tracker.tick(makeTime(9, 30)), isFalse);
    expect(tracker.index, 0);
  });
}

void _registerPlatformArrivalTests(
  DateTime Function(int, int, [int]) makeTime,
  String Function(int, int) formatTimestamp,
  List<Leg> Function() makeRideLegs,
) {
  test('update reaching the platform after the planned departure '
      'shifts by the next departure', () {
    final tracker = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    expect(
      tracker.update(37.501, 127.0, accuracyMeters: 8, now: makeTime(9, 7)),
      isTrue,
    ); // 09:05 차를 놓침 → 09:09 차
    expect(tracker.shift, const Duration(minutes: 4));
    expect(tracker.tick(makeTime(9, 20, 30)), isFalse);
    expect(tracker.tick(makeTime(9, 24)), isTrue); // 09:20 + 4분
    expect(tracker.index, 2);
  });

  test('update reaching the platform late without next departures '
      'shifts by the lateness', () {
    final legs = makeRideLegs()
      ..[1] = makeLeg(
        'SUBWAY',
        37.52,
        127.0,
        start: formatTimestamp(9, 5),
        end: formatTimestamp(9, 20),
      );
    final tracker = LegTracker(legs, now: makeTime(9, 0));
    expect(
      tracker.update(37.501, 127.0, accuracyMeters: 8, now: makeTime(9, 8)),
      isTrue,
    );
    expect(tracker.shift, const Duration(minutes: 3));
  });
}

void _registerLatenessShiftTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function() makeRideLegs,
) {
  test('constructor after the first leg start shifts by the lateness', () {
    expect(
      LegTracker(makeRideLegs(), now: makeTime(9, 3)).shift,
      const Duration(minutes: 3),
    );
    expect(
      LegTracker(makeRideLegs(), now: makeTime(8, 58)).shift,
      Duration.zero,
    );
  });

  test('next into a transit leg shifts by the latest departed train', () {
    final onPlanned = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    onPlanned.goToNext(now: makeTime(9, 8)); // 계획한 09:05 차에 탄 채 화면이 늦어 누름
    expect(onPlanned.shift, Duration.zero);
    final onLater = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    onLater.goToNext(now: makeTime(9, 10)); // 09:09 차
    expect(onLater.shift, const Duration(minutes: 4));
  });
}

void _registerPreviousTransitTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function() makeRideLegs,
) {
  test('prev back into a transit leg holds it until the latest departed '
      'train would arrive', () {
    final tracker = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    tracker.goToNext(now: makeTime(9, 4));
    expect(tracker.tick(makeTime(9, 20)), isTrue); // 열차가 늦었는데 시간표로 환승 통로까지 넘어감
    tracker.goToPrevious(now: makeTime(9, 21));
    expect(tracker.index, 1);
    expect(tracker.tick(makeTime(9, 21, 10)), isFalse);
    expect(
      tracker.tick(makeTime(9, 27)),
      isFalse,
    ); // 가장 최근 차(09:13) 기준 예상 도착 09:28
    expect(tracker.tick(makeTime(9, 28)), isTrue);
  });

  test('prev back into a transit leg whose expected end has passed '
      'shifts by the lateness', () {
    final tracker = LegTracker(makeRideLegs(), now: makeTime(9, 0));
    tracker.goToNext(now: makeTime(9, 4));
    expect(tracker.tick(makeTime(9, 20)), isTrue);
    tracker.goToPrevious(
      now: makeTime(9, 29),
    ); // 가장 최근 차(09:13) 기준 예상 도착 09:28 이 이미 지났다
    expect(tracker.shift, const Duration(minutes: 24));
    expect(tracker.tick(makeTime(9, 29, 5)), isFalse);
    expect(tracker.index, 1);
  });
}

void _registerWalkBeforeRideTests() {
  // 지하철을 타러 가는 도보 구간에서 그 열차를 이미 타고 가면 넘긴다.
  group('LegTracker update on the walk before a ride', () {
    // 09:00~09:05 도보(남쪽에서 출입구 37.4995 까지) → 09:05~09:20 2호선(승강장 37.5,127.0 에서 동쪽으로).
    // 위도 37.5 에서 경도 0.001도 ≈ 88m, 위도 0.00045도 ≈ 50m.
    DateTime makeTime(int hour, int minute, [int second = 0]) =>
        DateTime(2026, 11, 28, hour, minute, second);
    String formatTimestamp(int hour, int minute) =>
        makeTime(hour, minute).toIso8601String();
    final walkLine = encodePolyline([
      const LatLng(37.497, 127.0),
      const LatLng(37.4995, 127.0),
    ]);
    final railLine = encodePolyline([
      const LatLng(37.5, 127.0),
      const LatLng(37.5, 127.05),
    ]);
    List<Leg> walkThen(String mode) =>
        _buildWalkThen(mode, formatTimestamp, walkLine, railLine);
    List<Leg> makeLegsWithNext(List<String> next) =>
        _buildLegsWithNext(next, formatTimestamp, walkLine, railLine);

    _registerTrainSpeedAdvanceTests(makeTime, walkThen);
    _registerReplacedWalkTests(makeTime, walkThen, walkLine);
    _registerNearestDepartureTests(makeTime, makeLegsWithNext);
    _registerZeroShiftTests(
      makeTime,
      formatTimestamp,
      walkLine,
      railLine,
      makeLegsWithNext,
    );
    _registerPreviousBusTests(makeTime, formatTimestamp, walkThen);
    _registerNextBusTests(makeTime, walkThen);
  });
}

List<Leg> _buildWalkThen(
  String mode,
  String Function(int, int) formatTimestamp,
  String walkLine,
  String railLine,
) => [
  makeLeg(
    'WALK',
    37.4995,
    127.0,
    polyline: walkLine,
    start: formatTimestamp(9, 0),
    end: formatTimestamp(9, 5),
  ),
  makeLeg(
    mode,
    37.5,
    127.05,
    polyline: railLine,
    start: formatTimestamp(9, 5),
    end: formatTimestamp(9, 20),
    nextDepartures: [formatTimestamp(9, 9)],
  ),
  makeLeg(
    'WALK',
    37.502,
    127.05,
    start: formatTimestamp(9, 20),
    end: formatTimestamp(9, 23),
  ),
];

void _registerTrainSpeedAdvanceTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function(String) walkThen,
) {
  test('at train speed 1.4km along the next rail line '
      'advances on the second sample with zero shift', () {
    final tracker = LegTracker(walkThen('SUBWAY'), now: makeTime(9, 0));
    expect(
      tracker.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 4)),
      isFalse,
    ); // 승강장(출입구에서 55m)
    expect(
      tracker.update(
        37.50045,
        127.016,
        accuracyMeters: 15,
        now: makeTime(9, 8),
      ),
      isFalse,
    );
    expect(
      tracker.update(
        37.50045,
        127.016,
        accuracyMeters: 15,
        now: makeTime(9, 8, 2),
      ),
      isTrue,
    );
    expect(tracker.index, 1);
    // 이미 탄 것으로 본다 — 들어온 뒤 처음 떠나는 09:09 차가 아니라 계획한 차 기준
    expect(tracker.shift, Duration.zero);
  });
}

void _registerReplacedWalkTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function(String) walkThen,
  String walkLine,
) {
  test('with the walk leg replaced between the two samples '
      'keeps the count', () {
    final tracker = LegTracker(walkThen('SUBWAY'), now: makeTime(9, 0));
    tracker.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 4));
    expect(
      tracker.update(
        37.50045,
        127.016,
        accuracyMeters: 15,
        now: makeTime(9, 8),
      ),
      isFalse,
    );
    tracker.replaceCurrent([
      makeLeg('WALK', 37.4995, 127.0, polyline: walkLine),
    ], makeTime(9, 8, 1)); // 도보 이탈 재탐색
    expect(
      tracker.update(
        37.50045,
        127.016,
        accuracyMeters: 15,
        now: makeTime(9, 8, 2),
      ),
      isTrue,
    );
    expect(tracker.boardedByPosition, isTrue);
    tracker.goToNext(now: makeTime(9, 9));
    expect(tracker.boardedByPosition, isFalse);
  });
}

String formatIsoTime(int minute, int second) =>
    DateTime(2026, 11, 28, 9, minute, second).toIso8601String();

List<Leg> _buildLegsWithNext(
  List<String> next,
  String Function(int, int) formatTimestamp,
  String walkLine,
  String railLine,
) => [
  makeLeg(
    'WALK',
    37.4995,
    127.0,
    polyline: walkLine,
    start: formatTimestamp(9, 0),
    end: formatTimestamp(9, 5),
  ),
  makeLeg(
    'SUBWAY',
    37.5,
    127.05,
    polyline: railLine,
    start: formatTimestamp(9, 5),
    end: formatTimestamp(9, 20),
    nextDepartures: next,
  ),
  makeLeg(
    'WALK',
    37.502,
    127.05,
    start: formatTimestamp(9, 20),
    end: formatTimestamp(9, 23),
  ),
];

void _registerNearestDepartureTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function(List<String>) makeLegsWithNext,
) {
  test('at train speed shifts by the departure nearest to the estimated '
      'boarding time', () {
    // 지하철 구간 4.4km·15분. 1.4km 자리(계획상 4분 48초)에서 판정한다.
    // 계획한 09:05 차 — 판정 직전에 09:07:30 차가 떠났어도 그 차가 아니다
    final planned = LegTracker(
      makeLegsWithNext([formatIsoTime(7, 30)]),
      now: makeTime(9, 0),
    );
    planned.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 4));
    planned.update(
      37.50045,
      127.016,
      accuracyMeters: 15,
      now: makeTime(9, 7, 38),
    );
    expect(
      planned.update(
        37.50045,
        127.016,
        accuracyMeters: 15,
        now: makeTime(9, 7, 40),
      ),
      isTrue,
    );
    expect(planned.shift, Duration.zero);
    _expectLaterDepartureShift(makeTime, makeLegsWithNext);
  });
}

void _expectLaterDepartureShift(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function(List<String>) makeLegsWithNext,
) {
  // 09:07:30 차
  final later = LegTracker(
    makeLegsWithNext([formatIsoTime(7, 30), formatIsoTime(10, 0)]),
    now: makeTime(9, 0),
  );
  later.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 7));
  later.update(37.50045, 127.016, accuracyMeters: 15, now: makeTime(9, 12, 18));
  expect(
    later.update(
      37.50045,
      127.016,
      accuracyMeters: 15,
      now: makeTime(9, 12, 20),
    ),
    isTrue,
  );
  expect(later.shift, const Duration(minutes: 2, seconds: 30));
}

void _registerZeroShiftTests(
  DateTime Function(int, int, [int]) makeTime,
  String Function(int, int) formatTimestamp,
  String walkLine,
  String railLine,
  List<Leg> Function(List<String>) makeLegsWithNext,
) {
  test('at train speed with a departure still ahead or earlier than planned '
      'shifts by zero', () {
    _expectNotYetDepartedShift(makeTime, makeLegsWithNext);
    final realtime = _buildRealtimeDelayTracker(
      makeTime,
      formatTimestamp,
      walkLine,
      railLine,
    );
    _expectRealtimeDelayShift(makeTime, realtime);
  });
}

void _expectNotYetDepartedShift(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function(List<String>) makeLegsWithNext,
) {
  // 09:20:00 판정 — 추정 출발 09:15:12 에 아직 안 떠난 09:20:10 차가 계획 09:05 보다 가깝지만 그 차는 아니다
  final notYet = LegTracker(
    makeLegsWithNext([formatIsoTime(20, 10)]),
    now: makeTime(9, 0),
  );
  notYet.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 15));
  notYet.update(
    37.50045,
    127.016,
    accuracyMeters: 15,
    now: makeTime(9, 19, 58),
  );
  expect(
    notYet.update(
      37.50045,
      127.016,
      accuracyMeters: 15,
      now: makeTime(9, 20, 0),
    ),
    isTrue,
  );
  expect(notYet.shift, Duration.zero);
}

LegTracker _buildRealtimeDelayTracker(
  DateTime Function(int, int, [int]) makeTime,
  String Function(int, int) formatTimestamp,
  String walkLine,
  String railLine,
) {
  // 서버가 실시간으로 출발을 09:10 으로 늦췄고 다음 차 목록(시간표 그대로)에 09:08 이 남은 경우 — 09:08 차여도 0
  return LegTracker([
    makeLeg(
      'WALK',
      37.4995,
      127.0,
      polyline: walkLine,
      start: formatTimestamp(9, 0),
      end: formatTimestamp(9, 10),
    ),
    makeLeg(
      'SUBWAY',
      37.5,
      127.05,
      polyline: railLine,
      start: formatTimestamp(9, 10),
      end: formatTimestamp(9, 25),
      nextDepartures: [formatIsoTime(8, 0)],
    ),
    makeLeg(
      'WALK',
      37.502,
      127.05,
      start: formatTimestamp(9, 25),
      end: formatTimestamp(9, 28),
    ),
  ], now: makeTime(9, 0));
}

void _expectRealtimeDelayShift(
  DateTime Function(int, int, [int]) makeTime,
  LegTracker realtime,
) {
  realtime.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 7));
  realtime.update(
    37.50045,
    127.016,
    accuracyMeters: 15,
    now: makeTime(9, 12, 58),
  );
  expect(
    realtime.update(
      37.50045,
      127.016,
      accuracyMeters: 15,
      now: makeTime(9, 13, 0),
    ),
    isTrue,
  );
  expect(realtime.shift, Duration.zero);
}

void _registerPreviousBusTests(
  DateTime Function(int, int, [int]) makeTime,
  String Function(int, int) formatTimestamp,
  List<Leg> Function(String) walkThen,
) {
  test('at train speed when the previous leg was a bus '
      'keeps the walk leg', () {
    final busLine = encodePolyline([
      const LatLng(37.49, 127.0),
      const LatLng(37.497, 127.0),
    ]);
    final tracker = LegTracker([
      makeLeg(
        'BUS',
        37.497,
        127.0,
        polyline: busLine,
        start: formatTimestamp(8, 50),
        end: formatTimestamp(9, 0),
      ),
      ...walkThen('SUBWAY'),
    ], now: makeTime(8, 50));
    expect(
      tracker.update(37.497, 127.0, accuracyMeters: 8, now: makeTime(9, 0)),
      isTrue,
    ); // 하차 정류장 40m 안 — 도보로
    expect(tracker.walksToBoardRail, isFalse);
    tracker.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 1));
    tracker.update(37.50045, 127.016, accuracyMeters: 15, now: makeTime(9, 4));
    tracker.update(
      37.50045,
      127.016,
      accuracyMeters: 15,
      now: makeTime(9, 4, 2),
    );
    expect(tracker.index, 1);
  });
}

void _registerNextBusTests(
  DateTime Function(int, int, [int]) makeTime,
  List<Leg> Function(String) walkThen,
) {
  test('at train speed when the next leg is a bus keeps the walk leg', () {
    final tracker = LegTracker(walkThen('BUS'), now: makeTime(9, 0));
    tracker.update(37.5, 127.0, accuracyMeters: 15, now: makeTime(9, 4));
    tracker.update(37.50045, 127.016, accuracyMeters: 15, now: makeTime(9, 8));
    tracker.update(
      37.50045,
      127.016,
      accuracyMeters: 15,
      now: makeTime(9, 8, 2),
    );
    expect(tracker.index, 0);
  });
}

void _registerWalkLineJumpTests() {
  test('LegTracker update on a later walk line while on a transit leg '
      'jumps to that leg', () {
    // 지하에서 구간이 밀려 첫 지하철에 머문 채, 마지막 도보(37.53 에서 북쪽으로) 경로선 위 67m 지점에 나타난다.
    final last = encodePolyline([
      const LatLng(37.53, 127.0),
      const LatLng(37.532, 127.0),
    ]);
    final tracker = LegTracker([
      makeLeg('SUBWAY', 37.52, 127.0),
      makeLeg('WALK', 37.5201, 127.0, inStation: true),
      makeLeg('SUBWAY', 37.53, 127.0),
      makeLeg('WALK', 37.532, 127.0, polyline: last),
    ]);
    expect(tracker.update(37.5306, 127.0, accuracyMeters: 8), isFalse);
    expect(tracker.update(37.5306, 127.0, accuracyMeters: 8), isTrue);
    expect(tracker.index, 3);
  });
}

void _registerWalkLineKeepTests() {
  test('LegTracker update on a walk line two legs ahead while on a walk leg '
      'keeps the leg', () {
    // 첫 도보 경로선에서 동쪽으로 약 150m 떨어진 나란한 길이 마지막 도보 구간이다.
    const eastLongitude = 127.0017;
    final tracker = LegTracker([
      makeLeg(
        'WALK',
        37.502,
        127.0,
        polyline: encodePolyline([
          const LatLng(37.5, 127.0),
          const LatLng(37.502, 127.0),
        ]),
      ),
      makeLeg('SUBWAY', 37.52, 127.0),
      makeLeg(
        'WALK',
        37.502,
        eastLongitude,
        polyline: encodePolyline([
          const LatLng(37.5, eastLongitude),
          const LatLng(37.502, eastLongitude),
        ]),
      ),
    ]);
    tracker.update(37.5006, eastLongitude, accuracyMeters: 8);
    tracker.update(37.5006, eastLongitude, accuracyMeters: 8);
    expect(tracker.index, 0);
  });
}
