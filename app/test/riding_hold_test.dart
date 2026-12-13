import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';

import 'package:seoul_route/guide/leg_tracker.dart';
import 'package:seoul_route/models/itinerary.dart';

import 'support/polyline_encode.dart';

// 09:00~09:10 2호선(37.50 → 37.52) → 09:10~09:13 도보(37.52 → 37.5215, 대여소) → 09:13~ 따릉이(→ 37.53).
DateTime at(int minute, [int second = 0]) =>
    DateTime(2026, 9, 28, 9, minute, second);

Leg leg(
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
  start: at(startMinutes).toIso8601String(),
  end: at(endMinutes).toIso8601String(),
);

List<Leg> subwayThenBike() => [
  leg('SUBWAY', 37.50, 37.52, 0, 10),
  leg('WALK', 37.52, 37.5215, 10, 13),
  leg('BICYCLE', 37.5215, 37.53, 13, 25, rented: true),
];

void main() {
  test('LegTracker tick past the transit end time while in a vehicle '
      'holds the leg until walking', () {
    final tracker = LegTracker(subwayThenBike(), now: at(0));
    expect(tracker.tick(at(10, 30), activity: 'vehicle'), isFalse);
    expect(tracker.index, 0);
    expect(tracker.tick(at(10, 40), activity: 'walk'), isTrue);
    expect(tracker.index, 1);
  });

  test('LegTracker update at the transit end or on the next walk line '
      'while in a vehicle holds the leg', () {
    final tracker = LegTracker(subwayThenBike(), now: at(0));
    expect(
      tracker.update(
        37.5199,
        127.0,
        accuracyMeters: 10,
        now: at(9, 50),
        activity: 'vehicle',
      ),
      isFalse,
    ); // 끝점 11m
    expect(
      tracker.update(
        37.5210,
        127.0,
        accuracyMeters: 10,
        now: at(9, 55),
        activity: 'vehicle',
      ),
      isFalse,
    ); // 도보 경로선 111m
    expect(
      tracker.update(
        37.5210,
        127.0,
        accuracyMeters: 10,
        now: at(10, 0),
        activity: 'vehicle',
      ),
      isFalse,
    );
    expect(tracker.index, 0);
    expect(
      tracker.update(
        37.5199,
        127.0,
        accuracyMeters: 10,
        now: at(10, 5),
        activity: 'walk',
      ),
      isTrue,
    );
    expect(tracker.index, 1);
  });

  test('LegTracker update at the end of the walk after transit '
      'while in a vehicle holds the leg', () {
    final tracker = LegTracker(subwayThenBike(), now: at(0));
    tracker.next(now: at(10)); // 시간표 넘김 등으로 이미 도보 구간
    expect(
      tracker.update(
        37.5214,
        127.0,
        accuracyMeters: 49,
        now: at(10, 10),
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
        now: at(11),
        activity: 'walk',
      ),
      isTrue,
    );
    expect(tracker.index, 2);
  });

  test('LegTracker update at the transit end before a transfer walk '
      'while in a vehicle advances', () {
    final tracker = LegTracker([
      leg('SUBWAY', 37.50, 37.51, 0, 10),
      leg('WALK', 37.51, 37.5101, 10, 12),
      leg('SUBWAY', 37.5101, 37.52, 13, 20),
    ], now: at(0));
    expect(
      tracker.update(
        37.5099,
        127.0,
        accuracyMeters: 10,
        now: at(10),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(tracker.index, 1);
  });

  test('LegTracker update at the transit end before another transit leg '
      'while in a vehicle advances', () {
    final tracker = LegTracker([
      leg('BUS', 37.50, 37.51, 0, 10),
      leg('BUS', 37.51, 37.52, 11, 20),
    ], now: at(0));
    expect(
      tracker.update(
        37.5099,
        127.0,
        accuracyMeters: 10,
        now: at(10),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(tracker.index, 1);
  });

  // 자전거를 탈것으로 잘못 판정해도 걷기·따릉이 구간 사이 넘김은 막지 않는다.
  test('LegTracker update between walk and bicycle legs '
      'with vehicle activity advances', () {
    final tracker = LegTracker([
      leg('WALK', 37.50, 37.501, 0, 2),
      leg('BICYCLE', 37.501, 37.51, 2, 10, rented: true),
      leg('WALK', 37.51, 37.511, 10, 12),
    ], now: at(0));
    expect(
      tracker.update(
        37.5009,
        127.0,
        accuracyMeters: 10,
        now: at(2),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(
      tracker.update(
        37.5099,
        127.0,
        accuracyMeters: 10,
        now: at(10),
        activity: 'vehicle',
      ),
      isTrue,
    );
    expect(tracker.index, 2);
  });
}
