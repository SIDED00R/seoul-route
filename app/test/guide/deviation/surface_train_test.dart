import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/deviation/surface_train.dart';
import 'package:seoul_route/guide/progress/leg_tracker.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

import '../../support/guide_harness.dart';
import '../../support/polyline_encode.dart';

final _base = DateTime(2026, 12, 29, 9);

/// 합성 좌표. 버스 노선은 37.5 에서 동쪽으로 간다.
Leg _makeLeg(String mode) => Leg(
  mode: mode,
  durationSeconds: 1200,
  distanceMeters: 0,
  fromName: '가',
  toName: '나',
  fromLatitude: 37.5,
  fromLongitude: 127,
  toLatitude: 37.5,
  toLongitude: 127.05,
  route: '',
  rentedBike: false,
  transitLeg: true,
  inStation: false,
  polyline: encodePolyline(const [LatLng(37.5, 127), LatLng(37.5, 127.05)]),
  start: _base.toIso8601String(),
  end: _base.add(const Duration(minutes: 20)).toIso8601String(),
);

class _Ride {
  _Ride({String mode = 'BUS'}) {
    api.onSurfaceTrack = true;
    detector = SurfaceTrainDetector(
      api,
      LegTracker([_makeLeg(mode)], now: _base),
    );
  }

  final api = ReplanApi();
  late final SurfaceTrainDetector detector;
  DateTime _at = _base;
  double _north = 300, _east = 0;

  /// gapSeconds 마다 위치를 넣고, 다시 찾으라고 한 횟수를 돌려준다. 버스 노선에서 북쪽으로 300m 떨어진 곳에서 시작한다.
  Future<int> move(
    int seconds, {
    double north = 0,
    double east = 0,
    int gapSeconds = 2,
    double accuracyMeters = 12,
  }) async {
    var asked = 0;
    for (var passed = 0; passed < seconds; passed += gapSeconds) {
      _at = _at.add(Duration(seconds: gapSeconds));
      _north += north * gapSeconds / seconds;
      _east += east * gapSeconds / seconds;
      final here = LatLng(37.5 + _north / 111320, 127 + _east / 88300);
      if (detector.update(here, accuracyMeters, _at, paused: false)) asked++;
      await Future<void>.delayed(Duration.zero);
    }
    return asked;
  }
}

void main() {
  _registerConfirmedTests();
  _registerNotAskedTests();
}

void _registerConfirmedTests() {
  for (final gapSeconds in [2, 6]) {
    test('SurfaceTrainDetector at train speed on the track with a position '
        'every $gapSeconds s is riding', () async {
      final ride = _Ride();
      await ride.move(66, north: 1000, gapSeconds: gapSeconds);
      expect(ride.api.trackQueries, isNotEmpty);
      expect(ride.api.trackQueries.last.length, lessThanOrEqualTo(60));
      expect(ride.detector.isRiding, isTrue);
    });
  }

  test('SurfaceTrainDetector riding asks to replan every 10 s until it is '
      'replanned', () async {
    final ride = _Ride();
    await ride.move(60, north: 1000);
    expect(await ride.move(30, north: 400), 3);
    ride.detector.markReplanned();
    expect(ride.detector.isRiding, isFalse);
    expect(await ride.move(30, north: 400), 0);
  });

  test(
    'SurfaceTrainDetector riding without a station for 5 min gives up',
    () async {
      final ride = _Ride();
      await ride.move(60, north: 1000);
      await ride.move(290, accuracyMeters: 40);
      expect(ride.detector.isRiding, isTrue);
      await ride.move(20, accuracyMeters: 40);
      expect(ride.detector.isRiding, isFalse);
    },
  );
}

void _registerNotAskedTests() {
  test('SurfaceTrainDetector off the track is not riding', () async {
    final ride = _Ride()..api.onSurfaceTrack = false;
    await ride.move(90, north: 1500);
    expect(ride.api.trackQueries, isNotEmpty);
    expect(ride.detector.isRiding, isFalse);
  });

  test(
    'SurfaceTrainDetector at the speed of a city bus does not ask',
    () async {
      final ride = _Ride();
      await ride.move(300, north: 2400);
      expect(ride.api.trackQueries, isEmpty);
    },
  );

  test(
    'SurfaceTrainDetector along the line of the planned bus does not ask',
    () async {
      final ride = _Ride();
      await ride.move(30, north: -300);
      await ride.move(120, east: 2400);
      expect(ride.api.trackQueries, isEmpty);
    },
  );

  test(
    'SurfaceTrainDetector with positions missing for 20 s starts over',
    () async {
      final ride = _Ride();
      await ride.move(40, north: 700);
      await ride.move(20, north: 350, gapSeconds: 20);
      await ride.move(40, north: 700);
      expect(ride.api.trackQueries, isEmpty);
    },
  );

  test('SurfaceTrainDetector with rough positions does not ask', () async {
    final ride = _Ride();
    await ride.move(120, north: 2000, accuracyMeters: 40);
    expect(ride.api.trackQueries, isEmpty);
  });

  test('SurfaceTrainDetector on a planned train does not ask', () async {
    final ride = _Ride(mode: 'SUBWAY');
    await ride.move(120, north: 2000);
    expect(ride.api.trackQueries, isEmpty);
  });
}
