import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';

import 'package:seoul_route/guide/stop_tracker.dart';
import 'package:seoul_route/route/itinerary.dart';
import 'package:seoul_route/route/leg_detail.dart';

// 남쪽 (37.5) 에서 북쪽 (37.504) 으로 가는 지하철 구간. 중간 정차 3곳(111m 간격), 09:00 출발.
const start = '2026-09-18T09:00:00+09:00';
final line = [const LatLng(37.5, 127.0), const LatLng(37.504, 127.0)];
final leg = Leg(
  mode: 'SUBWAY',
  durationSeconds: 480,
  distanceMeters: 445,
  fromName: '출발역',
  toName: '하차역',
  fromLatitude: 37.5,
  fromLongitude: 127.0,
  toLatitude: 37.504,
  toLongitude: 127.0,
  route: '2호선',
  rentedBike: false,
  transitLeg: true,
  polyline: '',
  start: start,
  end: '2026-09-18T09:08:00+09:00',
  headsign: '성수',
  stops: const [
    TransitStop(
      name: '역1',
      latitude: 37.501,
      longitude: 127.0,
      offsetSeconds: 120,
    ),
    TransitStop(
      name: '역2',
      latitude: 37.502,
      longitude: 127.0,
      offsetSeconds: 240,
    ),
    TransitStop(
      name: '역3',
      latitude: 37.503,
      longitude: 127.0,
      offsetSeconds: 360,
    ),
  ],
);
DateTime makeTime(int seconds) =>
    DateTime.parse(start).add(Duration(seconds: seconds));

void main() {
  _registerTimetableTests();
  _registerPlatformWaitTests();
  _registerDelayTrackingTests();
  _registerTimetableDecreaseTests();
  _registerStopProximityTests();
  _registerBackwardJumpTests();
  _registerNoIntermediateStopTests();
}

void _registerTimetableTests() {
  test('StopTracker countRemainingStops with accurate position on the line '
      'counts the stops ahead of the position', () {
    final tracker = StopTracker(leg, line);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, makeTime(0)),
      4,
    ); // 정차 3 + 하차역
    expect(tracker.findNextStopName(), '역1');
    expect(tracker.countRemainingStops(37.5015, 127.0, 8, makeTime(60)), 3);
    expect(tracker.findNextStopName(), '역2');
    expect(tracker.countRemainingStops(37.5035, 127.0, 8, makeTime(300)), 1);
    expect(tracker.findNextStopName(), isNull); // 다음이 하차역
  });

  test('StopTracker countRemainingStops without position or with accuracy '
      'over 50m counts by the timetable', () {
    final tracker = StopTracker(leg, line);
    expect(tracker.countRemainingStops(null, null, 0, makeTime(10)), 4);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 51, makeTime(250)),
      2,
    ); // 역1·역2 통과, 역3 과 하차역만 남음
    expect(tracker.findNextStopName(), '역3');
  });

  test('StopTracker countRemainingStops with a shift delays the timetable '
      'by it', () {
    final tracker = StopTracker(leg, line, shift: const Duration(minutes: 4));
    expect(
      tracker.countRemainingStops(null, null, 0, makeTime(250)),
      4,
    ); // 밀지 않았다면 2 였을 시각
    expect(tracker.countRemainingStops(null, null, 0, makeTime(250 + 240)), 2);
  });
}

void _registerPlatformWaitTests() {
  // 계획한 차를 놓치고 늦은 차를 타면, 구간에 들어올 때 한 번 잰 shift 로는 그 지연을 알 수 없다(승강장에 닿기 전에
  // 구간이 넘어가면 shift 는 0 이다). 승강장에서 계획 시각이 지나도록 기다린 것을 위치로 읽어 시간표를 민다.
  test('StopTracker countRemainingStops after waiting at the platform '
      'past departure delays the timetable by the wait', () {
    final tracker = StopTracker(leg, line);
    expect(tracker.countRemainingStops(37.5, 127.0, 8, makeTime(0)), 4);
    // 계획 출발(0초)이 지나도록 승강장에 그대로 있다 — 열차는 적어도 240초 늦다.
    expect(tracker.countRemainingStops(37.5, 127.0, 8, makeTime(240)), 4);
    // 위치가 끊긴 채 계획 하차 시각(480초)이 지나도, 민 시간표로는 아직 역1 도 지나지 않았다.
    expect(tracker.countRemainingStops(null, null, 0, makeTime(300)), 4);
    expect(tracker.countRemainingStops(null, null, 0, makeTime(470)), 3);
    expect(tracker.findNextStopName(), '역2');
    expect(
      tracker.countRemainingStops(null, null, 0, makeTime(721)),
      1,
    ); // 민 시간표로 하차역 직전
    expect(tracker.findNextStopName(), isNull);
  });

  // 정차 사이를 계획대로 달리는 것은 지연이 아니다.
  test('StopTracker countRemainingStops with on-schedule position between '
      'stops adds no delay', () {
    final tracker = StopTracker(leg, line);
    expect(
      tracker.countRemainingStops(37.5005, 127.0, 8, makeTime(60)),
      4,
    ); // 출발역과 역1 사이 절반, 계획대로
    expect(
      tracker.countRemainingStops(null, null, 0, makeTime(121)),
      3,
    ); // 역1 계획 시각이 지나면 그대로 줄어든다
  });
}

void _registerDelayTrackingTests() {
  test('StopTracker countRemainingStops with a sample jumped back behind '
      'a passed stop adds no delay', () {
    final tracker = StopTracker(leg, line);
    expect(
      tracker.countRemainingStops(37.5008, 127.0, 8, makeTime(96)),
      3,
    ); // 역1 을 20여 m 앞둔 지점 — 통과로 센다
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, makeTime(240)),
      3,
    ); // 출발점으로 튄 표본
    expect(
      tracker.countRemainingStops(null, null, 0, makeTime(361)),
      1,
    ); // 지연이 잡히지 않아 시간표가 그대로 센다
  });

  // 지연은 늦은 쪽으로만 키운다.
  test('StopTracker countRemainingStops with a smaller delay observed later '
      'keeps the larger delay', () {
    final tracker = StopTracker(leg, line);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, makeTime(240)),
      4,
    ); // 승강장에서 240초 기다렸다
    expect(
      tracker.countRemainingStops(37.5005, 127.0, 8, makeTime(250)),
      4,
    ); // 계획(60초)보다 190초 늦은 지점 — 240초를 줄이지 않는다
    expect(tracker.countRemainingStops(null, null, 0, makeTime(330)), 4);
  });
}

void _registerTimetableDecreaseTests() {
  // 남은 정거장 수에는 시간표로 줄어든 값도 섞인다.
  test('StopTracker countRemainingStops with position at the platform after '
      'a timetable decrease still measures the wait', () {
    final tracker = StopTracker(leg, line);
    expect(tracker.countRemainingStops(37.5, 127.0, 8, makeTime(0)), 4);
    expect(
      tracker.countRemainingStops(null, null, 0, makeTime(121)),
      3,
    ); // 위치가 끊긴 사이 시간표가 줄인다
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, makeTime(240)),
      3,
    ); // 실은 아직 출발역이다
    expect(
      tracker.countRemainingStops(null, null, 0, makeTime(361)),
      3,
    ); // 기다린 240초가 반영돼 더 줄지 않는다
  });
}

void _registerStopProximityTests() {
  // offsetSeconds 는 도착 시각이고 출발 시각은 받아오지 않는다. 계획대로 서 있는 시간을 지연으로 세면 안 된다.
  test('StopTracker countRemainingStops with position within 30m of a stop '
      'adds no delay', () {
    final tracker = StopTracker(leg, line);
    expect(
      tracker.countRemainingStops(37.501, 127.0, 8, makeTime(150)),
      3,
    ); // 역1(계획 도착 120초) 위에 서 있다
    expect(
      tracker.countRemainingStops(null, null, 0, makeTime(241)),
      2,
    ); // 역2 계획 시각까지 그대로 센다

    // 떠난 쪽도 같다.
    final past = StopTracker(leg, line);
    expect(
      past.countRemainingStops(37.50118, 127.0, 8, makeTime(150)),
      3,
    ); // 역1 을 20m 지난 지점
    expect(past.countRemainingStops(null, null, 0, makeTime(241)), 2);
  });
}

void _registerBackwardJumpTests() {
  test('StopTracker countRemainingStops with position jumped backwards '
      'never increases', () {
    final tracker = StopTracker(leg, line);
    expect(tracker.countRemainingStops(37.5035, 127.0, 8, makeTime(300)), 1);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, makeTime(310)),
      1,
    ); // 위치가 뒤로 튀어도 그대로
  });
}

void _registerNoIntermediateStopTests() {
  test('StopTracker countRemainingStops with no intermediate stops '
      'returns 1', () {
    final bare = StopTracker(
      Leg(
        mode: 'BUS',
        durationSeconds: 300,
        distanceMeters: 1000,
        fromName: 'a',
        toName: 'b',
        fromLatitude: 37.5,
        fromLongitude: 127.0,
        toLatitude: 37.504,
        toLongitude: 127.0,
        route: '402',
        rentedBike: false,
        transitLeg: true,
        polyline: '',
        start: start,
        end: '2026-09-18T09:05:00+09:00',
      ),
      line,
    );
    expect(bare.countRemainingStops(37.5, 127.0, 8, makeTime(0)), 1);
    expect(bare.findNextStopName(), isNull);
  });
}
