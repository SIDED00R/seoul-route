import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:sensors_plus/sensors_plus.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_screen.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/nearby_station.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/route/itinerary.dart';
import 'package:seoul_route/route/plan_request.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../support/guide_harness.dart';
import '../support/polyline_encode.dart';

final _base = DateTime(2026, 12, 29, 8);
const _groundHpa = 1020.0;

// 합성 좌표. 37.5 에서 북쪽으로 걸어 버스를 타러 가고, 가역은 그 길 중간에 있다. 도착지는 가역에서 약 4.4km 다.
const _stationLatitude = 37.502;
const _destination = Place(
  name: '도착지',
  address: '',
  latitude: 37.502,
  longitude: 127.05,
);
const _request = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: _destination,
  segmentModes: [SegmentMode.bus],
);
const _deepStation = NearbyStation(
  name: '가',
  position: LatLng(_stationLatitude, 127.0),
  platformDepthsMeters: [18],
  allDepthsKnown: true,
);

/// 값을 테스트가 밀어 넣는 기압 센서.
class _FakeBarometer extends SensorsPlatform {
  final controller = StreamController<BarometerEvent>.broadcast();

  @override
  Stream<BarometerEvent> barometerEventStream({
    Duration samplingPeriod = SensorInterval.normalInterval,
  }) => controller.stream;
}

Leg _makeLeg(
  String mode,
  LatLng from,
  LatLng to, {
  required int start,
  required int end,
  String fromName = '출발',
}) => Leg(
  mode: mode,
  durationSeconds: (end - start) * 60.0,
  distanceMeters: 0,
  fromName: fromName,
  toName: 'Destination',
  fromLatitude: from.latitude,
  fromLongitude: from.longitude,
  toLatitude: to.latitude,
  toLongitude: to.longitude,
  route: mode == 'WALK' ? '' : '2호선',
  rentedBike: false,
  transitLeg: mode != 'WALK',
  inStation: false,
  polyline: encodePolyline([from, to]),
  start: _base.add(Duration(minutes: start)).toIso8601String(),
  end: _base.add(Duration(minutes: end)).toIso8601String(),
);

Itinerary _makeItinerary(List<Leg> legs) => Itinerary(
  start: legs.first.start,
  end: legs.last.end,
  durationSeconds: 0,
  transfers: 0,
  walkDistanceMeters: 0,
  legs: legs,
);

/// 걸어가서 boardingMode 를 타고 도착지까지 가는 원래 경로.
Itinerary _makePlanned(String boardingMode, {String boardName = '나'}) =>
    _makeItinerary([
      _makeLeg(
        'WALK',
        const LatLng(37.5, 127),
        const LatLng(37.506, 127),
        start: 0,
        end: 12,
      ),
      _makeLeg(
        boardingMode,
        const LatLng(37.506, 127),
        const LatLng(37.502, 127.05),
        start: 12,
        end: 30,
        fromName: boardName,
      ),
    ]);

final _walkFirst = _makeItinerary([
  _makeLeg(
    'WALK',
    const LatLng(_stationLatitude, 127),
    const LatLng(37.502, 127.05),
    start: 4,
    end: 60,
  ),
]);
final _railFirst = _makeItinerary([
  _makeLeg(
    'SUBWAY',
    const LatLng(_stationLatitude, 127),
    const LatLng(37.502, 127.05),
    start: 10,
    end: 22,
    fromName: '가(2호선)',
  ),
]);

late FakeGeolocator geolocator;
late _FakeBarometer _barometer;
late ReplanApi api;
late DateTime clock;

void main() {
  const channel = MethodChannel('seoul_route/notification_permission');

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async => true);
    geolocator = FakeGeolocator();
    GeolocatorPlatform.instance = geolocator;
    final silent = SensorsPlatform.instance;
    _barometer = _FakeBarometer();
    SensorsPlatform.instance = _barometer;
    addTearDown(() => SensorsPlatform.instance = silent);
    api = ReplanApi()..station = _deepStation;
    clock = _base;
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
  });

  _registerEnteredStationTests();
  _registerKeptRouteTests();
  _registerLeftStationTests();
}

/// 안내를 켜고 지상에서 가역 입구까지 걷는다.
Future<_Walker> _startAtEntrance(
  WidgetTester tester, {
  Itinerary? planned,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      home: GuideScreen(
        api: api,
        request: _request,
        itinerary: planned ?? _makePlanned('BUS'),
        speak: (_) async {},
        clock: () => clock,
      ),
    ),
  );
  await settle(tester);
  final walker = _Walker(tester);
  await walker.move(180, north: 222, accuracyMeters: 5);
  return walker;
}

/// 1초마다 기압을, 2초마다 위치를 넣는다. 깊이는 8.3m 에 1hPa 로 바꾼다.
class _Walker {
  _Walker(this._tester);

  final WidgetTester _tester;
  double _north = 0, _east = 0, _depth = 0;

  GuideSession get session => ActiveGuide.instance.current!;

  Future<void> move(
    int seconds, {
    double north = 0,
    double east = 0,
    double? toDepth,
    double accuracyMeters = 25,
  }) async {
    final fromNorth = _north, fromEast = _east, fromDepth = _depth;
    for (var i = 1; i <= seconds; i++) {
      final ratio = i / seconds;
      clock = clock.add(const Duration(seconds: 1));
      _north = fromNorth + north * ratio;
      _east = fromEast + east * ratio;
      _depth = fromDepth + ((toDepth ?? fromDepth) - fromDepth) * ratio;
      _barometer.controller.add(
        BarometerEvent(_groundHpa + _depth / 8.3, clock),
      );
      if (i.isEven) {
        geolocator.controller.add(
          makePosition(
            37.5 + _north / 111320,
            127 + _east / 88300,
            accuracy: accuracyMeters,
          ),
        );
      }
      await settle(_tester);
    }
  }

  Future<void> close() async {
    ActiveGuide.instance.clear();
    await _tester.pumpWidget(const SizedBox());
    await _tester.pump(const Duration(seconds: 10));
  }
}

void _registerEnteredStationTests() {
  testWidgets('GuideSession waiting on the platform of an unplanned station '
      'switches to the itinerary boarding there', (tester) async {
    api.reply = PlanResult(itineraries: [_walkFirst, _railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepth: 18);
    await walker.move(30);

    final sent = api.plans.single;
    expect(sent.originOnBoard, isTrue);
    expect(sent.origin.latitude, _stationLatitude);
    expect(sent.segmentModes, [SegmentMode.transit]);
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['SUBWAY']);
    expect(walker.session.waitingForTrain, isTrue);
    await walker.close();
  });
}

void _registerKeptRouteTests() {
  testWidgets('GuideSession waiting on the platform without an itinerary '
      'boarding there keeps the planned route', (tester) async {
    api.reply = PlanResult(itineraries: [_walkFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepth: 18);
    await walker.move(30);

    expect(api.plans, hasLength(1));
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['WALK', 'BUS']);
    await walker.close();
  });

  testWidgets('GuideSession walking off the route in an arcade above the '
      'platform does not replan', (tester) async {
    final walker = await _startAtEntrance(tester);
    await walker.move(20, toDepth: 6);
    await walker.move(120, east: 130);

    expect(api.plans, isEmpty);
    await walker.close();
  });

  testWidgets('GuideSession waiting on the platform of the planned station '
      'does not replan', (tester) async {
    final walker = await _startAtEntrance(
      tester,
      planned: _makePlanned('SUBWAY', boardName: '가(2호선)'),
    );
    await walker.move(60, toDepth: 18);
    await walker.move(60);

    expect(api.plans, isEmpty);
    await walker.close();
  });
}

void _registerLeftStationTests() {
  testWidgets('GuideSession back outside without boarding at the unplanned '
      'station replans from there in the requested mode', (tester) async {
    api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepth: 18);
    await walker.move(30);
    api.reply = PlanResult(itineraries: [_walkFirst]);
    await walker.move(60, toDepth: 0);

    expect(api.plans, hasLength(2));
    final sent = api.plans.last;
    expect(sent.originOnBoard, isFalse);
    expect(sent.segmentModes, [SegmentMode.bus]);
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['WALK']);
    await walker.close();
  });
}
