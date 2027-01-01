import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';

import 'package:seoul_route/guide/progress/stop_tracker.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/itinerary/leg_detail.dart';

// 남쪽 (37.5) 에서 북쪽 (37.504) 으로 가는 지하철 구간. 중간 정차 3곳(111m 간격), 09:00 출발.
const _start = '2026-09-18T09:00:00+09:00';
final _line = [const LatLng(37.5, 127.0), const LatLng(37.504, 127.0)];
final _leg = Leg(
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
  start: _start,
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
DateTime _makeTime(int seconds) =>
    DateTime.parse(_start).add(Duration(seconds: seconds));

void main() {
  _registerTimetableTests();
  _registerPlatformWaitTests();
  _registerOnScheduleTests();
  _registerDelayTrackingTests();
  _registerUpdateShiftTests();
  _registerTimetableDecreaseTests();
  _registerStopProximityTests();
  _registerBackwardJumpTests();
}

void _registerTimetableTests() {
  test('StopTracker countRemainingStops with accurate position on the line '
      'counts the stops ahead of the position', () {
    final tracker = StopTracker(_leg, _line);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(0)),
      4,
    ); // 정차 3 + 하차역
    expect(tracker.findNextStopName(), '역1');
    expect(tracker.countRemainingStops(37.5015, 127.0, 8, _makeTime(60)), 3);
    expect(tracker.findNextStopName(), '역2');
    expect(tracker.countRemainingStops(37.5035, 127.0, 8, _makeTime(300)), 1);
    expect(tracker.findNextStopName(), isNull); // 다음이 하차역
  });

  test('StopTracker countRemainingStops without position or with accuracy '
      'over 50m counts by the timetable', () {
    final tracker = StopTracker(_leg, _line);
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(10)), 4);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 51, _makeTime(250)),
      2,
    ); // 역1·역2 통과, 역3 과 하차역만 남음
    expect(tracker.findNextStopName(), '역3');
  });

  test('StopTracker countRemainingStops with a shift delays the timetable '
      'by it', () {
    final tracker = StopTracker(_leg, _line, shift: const Duration(minutes: 4));
    expect(
      tracker.countRemainingStops(null, null, 0, _makeTime(250)),
      4,
    ); // 밀지 않았다면 2 였을 시각
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(490)), 2);
  });
}

void _registerPlatformWaitTests() {
  // 계획한 차를 놓치고 늦은 차를 타면, 구간에 들어올 때 한 번 잰 shift 로는 그 지연을 알 수 없다(승강장에 닿기 전에
  // 구간이 넘어가면 shift 는 0 이다). 승강장에서 계획 시각이 지나도록 기다린 것을 위치로 읽어 시간표를 민다.
  test('StopTracker countRemainingStops after waiting at the platform '
      'past departure delays the timetable by the wait', () {
    final tracker = StopTracker(_leg, _line);
    expect(tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(0)), 4);
    // 계획 출발(0초)이 지나도록 승강장에 그대로 있다 — 열차는 적어도 240초 늦다.
    expect(tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(240)), 4);
    // 위치가 끊긴 채 계획 하차 시각(480초)이 지나도, 민 시간표로는 아직 역1 도 지나지 않았다.
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(300)), 4);
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(470)), 3);
    expect(tracker.findNextStopName(), '역2');
    expect(
      tracker.countRemainingStops(null, null, 0, _makeTime(721)),
      1,
    ); // 민 시간표로 하차역 직전
    expect(tracker.findNextStopName(), isNull);
  });

  // 정확도 50m 를 넘는 승강장 위치는 경로선에 댈 수 없어, 기다린 시간을 따로 알려 준다.
  test('StopTracker countRemainingStops after waiting with imprecise '
      'positions delays the timetable by the wait', () {
    final tracker = StopTracker(_leg, _line)..observeWaiting(_makeTime(240));
    expect(tracker.countRemainingStops(37.5, 127.0, 70, _makeTime(300)), 4);
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(361)), 3);
  });
}

void _registerOnScheduleTests() {
  // 정차 사이를 계획대로 달리는 것은 지연이 아니다.
  test('StopTracker countRemainingStops with on-schedule position between '
      'stops adds no delay', () {
    final tracker = StopTracker(_leg, _line);
    expect(
      tracker.countRemainingStops(37.5005, 127.0, 8, _makeTime(60)),
      4,
    ); // 출발역과 역1 사이 절반, 계획대로
    expect(
      tracker.countRemainingStops(null, null, 0, _makeTime(121)),
      3,
    ); // 역1 계획 시각이 지나면 그대로 줄어든다
  });
}

void _registerDelayTrackingTests() {
  test('StopTracker countRemainingStops with a sample jumped back behind '
      'a passed stop adds no delay', () {
    final tracker = StopTracker(_leg, _line);
    expect(
      tracker.countRemainingStops(37.5008, 127.0, 8, _makeTime(96)),
      3,
    ); // 역1 을 20여 m 앞둔 지점 — 통과로 센다
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(240)),
      3,
    ); // 출발점으로 튄 표본
    expect(
      tracker.countRemainingStops(null, null, 0, _makeTime(361)),
      1,
    ); // 지연이 잡히지 않아 시간표가 그대로 센다
  });

  // 지연은 늦은 쪽으로만 키운다.
  test('StopTracker countRemainingStops with a smaller delay observed later '
      'keeps the larger delay', () {
    final tracker = StopTracker(_leg, _line);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(240)),
      4,
    ); // 승강장에서 240초 기다렸다
    expect(
      tracker.countRemainingStops(37.5005, 127.0, 8, _makeTime(250)),
      4,
    ); // 계획(60초)보다 190초 늦은 지점 — 240초를 줄이지 않는다
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(330)), 4);
  });
}

void _registerUpdateShiftTests() {
  test('StopTracker updateShift to an earlier train keeps the passed '
      'stops', () {
    final tracker = StopTracker(
      _leg,
      _line,
      shift: const Duration(minutes: 10),
    );
    expect(tracker.countRemainingStops(37.5025, 127.0, 8, _makeTime(240)), 2);
    tracker.updateShift(const Duration(minutes: 3));
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(240)), 2);
  });
}

void _registerTimetableDecreaseTests() {
  // 남은 정거장 수에는 시간표로 줄어든 값도 섞인다.
  test('StopTracker countRemainingStops with position at the platform after '
      'a timetable decrease still measures the wait', () {
    final tracker = StopTracker(_leg, _line);
    expect(tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(0)), 4);
    expect(
      tracker.countRemainingStops(null, null, 0, _makeTime(121)),
      3,
    ); // 위치가 끊긴 사이 시간표가 줄인다
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(240)),
      3,
    ); // 실은 아직 출발역이다
    expect(
      tracker.countRemainingStops(null, null, 0, _makeTime(361)),
      3,
    ); // 기다린 240초가 반영돼 더 줄지 않는다
  });
}

void _registerStopProximityTests() {
  // offsetSeconds 는 도착 시각이고 출발 시각은 받아오지 않는다. 계획대로 서 있는 시간을 지연으로 세면 안 된다.
  test('StopTracker countRemainingStops with position standing at a stop adds '
      'no delay', () {
    final tracker = StopTracker(_leg, _line);
    expect(
      tracker.countRemainingStops(37.501, 127.0, 8, _makeTime(150)),
      3,
    ); // 역1(계획 도착 120초) 위에 서 있다
    expect(
      tracker.countRemainingStops(null, null, 0, _makeTime(241)),
      2,
    ); // 역2 계획 시각까지 그대로 센다
  });

  test('StopTracker countRemainingStops with position 20m past a stop adds no '
      'delay', () {
    final tracker = StopTracker(_leg, _line);
    expect(tracker.countRemainingStops(37.50118, 127.0, 8, _makeTime(150)), 3);
    expect(tracker.countRemainingStops(null, null, 0, _makeTime(241)), 2);
  });
}

void _registerBackwardJumpTests() {
  test('StopTracker countRemainingStops with position jumped backwards '
      'never increases', () {
    final tracker = StopTracker(_leg, _line);
    expect(tracker.countRemainingStops(37.5035, 127.0, 8, _makeTime(300)), 1);
    expect(
      tracker.countRemainingStops(37.5, 127.0, 8, _makeTime(310)),
      1,
    ); // 위치가 뒤로 튀어도 그대로
  });
}
