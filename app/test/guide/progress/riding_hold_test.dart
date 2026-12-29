import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';

import 'package:seoul_route/guide/progress/leg_tracker.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

import '../../support/polyline_encode.dart';

// 09:00~09:10 2호선(37.50 → 37.52) → 09:10~09:13 도보(37.52 → 37.5215, 대여소) → 09:13~ 따릉이(→ 37.53).
DateTime _makeTime(int minute, [int second = 0]) =>
    DateTime(2026, 9, 28, 9, minute, second);

Leg _makeLeg(
  String mode,
  double fromLatitude,
  double toLatitude,
  int startMinutes,
  int endMinutes, {
  bool rented = false,
}) => Leg(
  mode: mode,
  durationSeconds: (endMinutes - startMinutes) * 60.0,
  distanceMeters: 100,
  fromName: 'a',
  toName: 'b',
  fromLatitude: fromLatitude,
  fromLongitude: 127.0,
  toLatitude: toLatitude,
  toLongitude: 127.0,
  route: '',
  rentedBike: rented,
  transitLeg: mode == 'BUS' || mode == 'SUBWAY',
  polyline: encodePolyline([
    LatLng(fromLatitude, 127.0),
    LatLng(toLatitude, 127.0),
  ]),
  start: _makeTime(startMinutes).toIso8601String(),
  end: _makeTime(endMinutes).toIso8601String(),
);

List<Leg> _makeSubwayThenBike() => [
  _makeLeg('SUBWAY', 37.50, 37.52, 0, 10),
  _makeLeg('WALK', 37.52, 37.5215, 10, 13),
  _makeLeg('BICYCLE', 37.5215, 37.53, 13, 25, rented: true),
];

void main() {
  _registerTransitEndHoldTests();
  _registerWalkEndHoldTests();
  _registerTransferAdvanceTests();
  _registerBicycleAdvanceTests();
}

void _registerTransitEndHoldTests() {
  test('LegTracker tick past the transit end time while in a vehicle '
      'holds the leg until walking', () {
    final tracker = LegTracker(_makeSubwayThenBike(), now: _makeTime(0));
    expect(tracker.tick(_makeTime(10, 30), activity: 'vehicle'), isFalse);
    expect(tracker.index, 0);
    expect(tracker.tick(_makeTime(10, 40), activity: 'walk'), isTrue);
    expect(tracker.index, 1);
  });

  test('LegTracker update at the transit end or on the next walk line '
      'while in a vehicle holds the leg', () {
    final tracker = LegTracker(_makeSubwayThenBike(), now: _makeTime(0));
    _expectHeldWhileInVehicle(tracker);
    expect(
      tracker.update(
        37.5199,
        127.0,
        accuracyMeters: 10,
        now: _makeTime(10, 5),
        activity: 'walk',
      ),
      isTrue,
    );
    expect(tracker.index, 1);
  });
}

void _expectHeldWhileInVehicle(LegTracker tracker) {
  expect(
    tracker.update(
      37.5199,
      127.0,
      accuracyMeters: 10,
      now: _makeTime(9, 50),
      activity: 'vehicle',
    ),
    isFalse,
  ); // 끝점 11m
  expect(
    tracker.update(
      37.5210,
      127.0,
      accuracyMeters: 10,
      now: _makeTime(9, 55),
      activity: 'vehicle',
    ),
    isFalse,
  ); // 도보 경로선 111m
  expect(
    tracker.update(
      37.5210,
      127.0,
      accuracyMeters: 10,
      now: _makeTime(10, 0),
      activity: 'vehicle',
    ),
    isFalse,
  );
  expect(tracker.index, 0);
}

void _registerWalkEndHoldTests() {
  test('LegTracker update at the end of the walk after transit '
      'while in a vehicle holds the leg', () {
    final tracker = LegTracker(_makeSubwayThenBike(), now: _makeTime(0));
    tracker.goToNext(now: _makeTime(10)); // 시간표 넘김 등으로 이미 도보 구간
    expect(
      tracker.update(
        37.5214,
        127.0,
        accuracyMeters: 49,
        now: _makeTime(10, 10),
        activity: 'vehicle',
      ),
      isFalse,
    ); // 끝점 11m
    expect(tracker.index, 1);
    expect(
      tracker.update(
        37.5214,
        127.0,
        accuracyMeters: 10,
        now: _makeTime(11),
        activity: 'walk',
      ),
      isTrue,
    );
    expect(tracker.index, 2);
  });
}

void _registerTransferAdvanceTests() {
  test('LegTracker update at the transit end before a transfer walk '
      'while in a vehicle advances', () {
    final tracker = LegTracker([
      _makeLeg('SUBWAY', 37.50, 37.51, 0, 10),
      _makeLeg('WALK', 37.51, 37.5101, 10, 12),
      _makeLeg('SUBWAY', 37.5101, 37.52, 13, 20),
    ], now: _makeTime(0));
    expect(
      tracker.update(
        37.5099,
        127.0,
        accuracyMeters: 10,
        now: _makeTime(10),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(tracker.index, 1);
  });

  test('LegTracker update at the transit end before another transit leg '
      'while in a vehicle advances', () {
    final tracker = LegTracker([
      _makeLeg('BUS', 37.50, 37.51, 0, 10),
      _makeLeg('BUS', 37.51, 37.52, 11, 20),
    ], now: _makeTime(0));
    expect(
      tracker.update(
        37.5099,
        127.0,
        accuracyMeters: 10,
        now: _makeTime(10),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(tracker.index, 1);
  });
}

void _registerBicycleAdvanceTests() {
  // 자전거를 탈것으로 잘못 판정해도 걷기·따릉이 구간 사이 넘김은 막지 않는다.
  test('LegTracker update between walk and bicycle legs '
      'with vehicle activity advances', () {
    final tracker = LegTracker([
      _makeLeg('WALK', 37.50, 37.501, 0, 2),
      _makeLeg('BICYCLE', 37.501, 37.51, 2, 10, rented: true),
      _makeLeg('WALK', 37.51, 37.511, 10, 12),
    ], now: _makeTime(0));
    expect(
      tracker.update(
        37.5009,
        127.0,
        accuracyMeters: 10,
        now: _makeTime(2),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(
      tracker.update(
        37.5099,
        127.0,
        accuracyMeters: 10,
        now: _makeTime(10),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(tracker.index, 2);
  });
}
