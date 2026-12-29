import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:sensors_plus/sensors_plus.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/deviation/nearby_station.dart';
import 'package:seoul_route/guide/guide_screen.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/plan/plan_request.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../support/guide_harness.dart';
import '../../support/polyline_encode.dart';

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
const _requestWithVia = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: _destination,
  via: [Place(name: '경유', address: '', latitude: 37.506, longitude: 127.0)],
);
const _deepStation = NearbyStation(
  name: '가',
  position: LatLng(_stationLatitude, 127.0),
  platformDepthsMeters: [18],
  unknownUnderground: false,
  unknownSurface: false,
);
const _elevatedStation = NearbyStation(
  name: '가',
  position: LatLng(_stationLatitude, 127.0),
  platformDepthsMeters: [-14],
  unknownUnderground: false,
  unknownSurface: false,
);
const _unknownStation = NearbyStation(
  name: '가',
  position: LatLng(_stationLatitude, 127.0),
  platformDepthsMeters: [],
  unknownUnderground: true,
  unknownSurface: true,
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
  required int startMinutes,
  required int endMinutes,
  String fromName = '출발',
}) => Leg.fromJson({
  'mode': mode,
  'duration_seconds': (endMinutes - startMinutes) * 60.0,
  'distance_meters': 0,
  'from_name': fromName,
  'to_name': 'Destination',
  'from_latitude': from.latitude,
  'from_longitude': from.longitude,
  'to_latitude': to.latitude,
  'to_longitude': to.longitude,
  'route': mode == 'WALK' ? '' : '2호선',
  'transit_leg': mode != 'WALK',
  'polyline': encodePolyline([from, to]),
  'start': _base.add(Duration(minutes: startMinutes)).toIso8601String(),
  'end': _base.add(Duration(minutes: endMinutes)).toIso8601String(),
});

Itinerary _makeItinerary(List<Leg> legs) => Itinerary(
  start: legs.first.start,
  end: legs.last.end,
  durationSeconds: 0,
  transferCount: 0,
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
        startMinutes: 0,
        endMinutes: 12,
      ),
      _makeLeg(
        boardingMode,
        const LatLng(37.506, 127),
        const LatLng(37.502, 127.05),
        startMinutes: 12,
        endMinutes: 30,
        fromName: boardName,
      ),
    ]);

/// 지하철에서 내린 뒤 _makePlanned('BUS') 를 이어 가는 원래 경로.
final _plannedAfterRail = _makeItinerary([
  _makeLeg(
    'SUBWAY',
    const LatLng(37.48, 127),
    const LatLng(37.5, 127),
    startMinutes: -6,
    endMinutes: 0,
  ),
  ..._makePlanned('BUS').legs,
]);

/// 버스를 타고 가역 옆을 지나 도착지까지 가는 원래 경로.
final _plannedOnBus = _makeItinerary([
  _makeLeg(
    'BUS',
    const LatLng(37.48, 127),
    const LatLng(37.52, 127),
    startMinutes: 0,
    endMinutes: 20,
  ),
]);
final _walkFirst = _makeItinerary([
  _makeLeg(
    'WALK',
    const LatLng(_stationLatitude, 127),
    const LatLng(37.502, 127.05),
    startMinutes: 4,
    endMinutes: 60,
  ),
]);
final _railFirst = _makeItinerary([
  _makeLeg(
    'SUBWAY',
    const LatLng(_stationLatitude, 127),
    const LatLng(37.502, 127.05),
    startMinutes: 10,
    endMinutes: 22,
    fromName: '가(2호선)',
  ),
]);

late FakeGeolocator _geolocator;
late _FakeBarometer _barometer;
late ReplanApi _api;
late DateTime _clock;

void main() {
  const channel = MethodChannel('seoul_route/notification_permission');

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async => true);
    _geolocator = FakeGeolocator();
    GeolocatorPlatform.instance = _geolocator;
    final silent = SensorsPlatform.instance;
    _barometer = _FakeBarometer();
    SensorsPlatform.instance = _barometer;
    addTearDown(() => SensorsPlatform.instance = silent);
    _api = ReplanApi()..station = _deepStation;
    _clock = _base;
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
  });

  _registerEnteredStationTests();
  _registerKeptRouteTests();
  _registerDownhillTests();
  _registerOffRouteBelowGroundTests();
  _registerOffRouteNearStationTests();
  _registerLeftStationTests();
  _registerBoardedTests();
  _registerElevatedStationTests();
  _registerUnderElevatedStationTests();
  _registerClimbElsewhereTests();
  _registerSurfaceTrainTests();
  _registerPendingWalkReplanTests();
}

/// 안내를 켜고 지상에서 가역 입구까지 걷는다.
Future<_Walker> _startAtEntrance(
  WidgetTester tester, {
  Itinerary? planned,
}) async {
  final walker = await _start(tester, planned: planned);
  await walker.move(180, northMeters: 222, accuracyMeters: 5);
  return walker;
}

Future<_Walker> _start(
  WidgetTester tester, {
  Itinerary? planned,
  PlanRequest request = _request,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      home: GuideScreen(
        api: _api,
        request: request,
        itinerary: planned ?? _makePlanned('BUS'),
        speak: (_) async {},
        clock: () => _clock,
      ),
    ),
  );
  await settle(tester);
  return _Walker(tester);
}

/// 1초마다 기압을, positionGapSeconds 초마다 위치를 넣는다. 깊이는 8.3m 에 1hPa 로 바꾼다.
class _Walker {
  _Walker(this._tester);

  final WidgetTester _tester;
  double _northMeters = 0, _eastMeters = 0, _depthMeters = 0;

  GuideSession get session => ActiveGuide.instance.current!;

  Future<void> move(
    int seconds, {
    double northMeters = 0,
    double eastMeters = 0,
    double? toDepthMeters,
    double accuracyMeters = 25,
    int positionGapSeconds = 2,
  }) async {
    final fromNorthMeters = _northMeters, fromEastMeters = _eastMeters;
    final fromDepthMeters = _depthMeters;
    final downMeters = (toDepthMeters ?? fromDepthMeters) - fromDepthMeters;
    for (var i = 1; i <= seconds; i++) {
      final ratio = i / seconds;
      _clock = _clock.add(const Duration(seconds: 1));
      _northMeters = fromNorthMeters + northMeters * ratio;
      _eastMeters = fromEastMeters + eastMeters * ratio;
      _depthMeters = fromDepthMeters + downMeters * ratio;
      _barometer.controller.add(
        BarometerEvent(_groundHpa + _depthMeters / 8.3, _clock),
      );
      if (i % positionGapSeconds == 0) {
        _geolocator.controller.add(
          makePosition(
            37.5 + _northMeters / 111320,
            127 + _eastMeters / 88300,
            accuracyMeters: accuracyMeters,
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
    _api.reply = PlanResult(itineraries: [_walkFirst, _railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepthMeters: 18);
    await walker.move(30);

    final sent = _api.plans.single;
    expect(sent.originOnBoard, isTrue);
    expect(sent.origin.latitude, _stationLatitude);
    expect(sent.segmentModes, [SegmentMode.transit]);
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['SUBWAY']);
    expect(walker.session.waitingForTrain, isTrue);
    await walker.close();
  });

  testWidgets('GuideSession on another train after the switch replans in '
      'transit although the request was bus only', (tester) async {
    _api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepthMeters: 18);
    await walker.move(30);
    await walker.move(120, northMeters: 2000);

    expect(_api.plans.length, greaterThan(1));
    final sent = _api.plans.last;
    expect(sent.originOnBoard, isTrue);
    expect(sent.segmentModes, [SegmentMode.transit]);
    await walker.close();
  });
}

void _registerDownhillTests() {
  testWidgets('GuideSession on a bus stopping downhill near a station keeps '
      'the planned route', (tester) async {
    _api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _start(tester, planned: _plannedOnBus);
    await walker.move(20, northMeters: -400, accuracyMeters: 5);
    await walker.move(60, northMeters: 600, toDepthMeters: 18);
    await walker.move(40);

    expect(_api.plans, isEmpty);
    await walker.close();
  });

  testWidgets('GuideSession walking with GNSS after a steep descent near a '
      'station keeps the planned route', (tester) async {
    _api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(40, northMeters: 40, toDepthMeters: 18);
    await walker.move(50, northMeters: 60, accuracyMeters: 5);

    expect(_api.plans, isEmpty);
    await walker.close();
  });
}

void _registerOffRouteBelowGroundTests() {
  testWidgets('GuideSession walking off the route after a steep descent '
      'without a station nearby replans the walk', (tester) async {
    _api.station = null;
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepthMeters: 9);
    await walker.move(120, eastMeters: 130);

    expect(_api.plans, isNotEmpty);
    expect(_api.plans.first.originOnBoard, isFalse);
    await walker.close();
  });

  testWidgets('GuideSession walking off the route far below the station ground '
      'without a station nearby replans the walk', (tester) async {
    _api
      ..station = null
      ..stationGroundHpa = _groundHpa - 2;
    final walker = await _start(tester);
    await walker.move(180, eastMeters: 200);

    _expectWalkReplanned();
    await walker.close();
  });
}

/// 첫 요청이 열차 안에서 찾는 것이 아니라 지금 자리에서 걷는 경로를 찾는 것인지 본다.
void _expectWalkReplanned() {
  expect(_api.plans, isNotEmpty);
  expect(_api.plans.first.originOnBoard, isFalse);
  expect(_api.plans.first.segmentModes, [SegmentMode.walk]);
}

void _registerKeptRouteTests() {
  testWidgets('GuideSession waiting on the platform without an itinerary '
      'boarding there keeps the planned route', (tester) async {
    _api.reply = PlanResult(itineraries: [_walkFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepthMeters: 18);
    await walker.move(30);

    expect(_api.plans, hasLength(1));
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['WALK', 'BUS']);
    await walker.close();
  });

  testWidgets('GuideSession walking off the route in an arcade above the '
      'platform does not replan', (tester) async {
    final walker = await _startAtEntrance(tester);
    await walker.move(20, toDepthMeters: 6);
    await walker.move(120, eastMeters: 130);

    expect(_api.plans, isEmpty);
    await walker.close();
  });

  testWidgets('GuideSession waiting on the platform of the planned station '
      'does not replan', (tester) async {
    final walker = await _startAtEntrance(
      tester,
      planned: _makePlanned('SUBWAY', boardName: '가(2호선)'),
    );
    await walker.move(60, toDepthMeters: 18);
    await walker.move(60);

    expect(_api.plans, isEmpty);
    await walker.close();
  });
}

void _registerOffRouteNearStationTests() {
  testWidgets('GuideSession walking off the route with GNSS after a steep '
      'descent near a station replans the walk', (tester) async {
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepthMeters: 9);
    await walker.move(75, eastMeters: 80, accuracyMeters: 5);

    _expectWalkReplanned();
    await walker.close();
  });

  testWidgets('GuideSession with a via place walking off the route after a '
      'steep descent replans the walk', (tester) async {
    final walker = await _start(tester, request: _requestWithVia);
    await walker.move(180, northMeters: 222, accuracyMeters: 5);
    await walker.move(60, toDepthMeters: 9);
    await walker.move(120, eastMeters: 130);

    _expectWalkReplanned();
    await walker.close();
  });

  testWidgets('GuideSession walking off the route after a train ride does not '
      'compare with the ground of the boarding station', (tester) async {
    _api.stationGroundHpa = _groundHpa - 3;
    final walker = await _start(tester, planned: _plannedAfterRail);
    await walker.move(2, northMeters: -600);
    walker.session.goToNextLeg();
    _api.stationGroundHpa = _groundHpa;
    await walker.move(60, northMeters: 600);
    await walker.move(120, eastMeters: 130);

    _expectWalkReplanned();
    await walker.close();
  });
}

void _registerLeftStationTests() {
  testWidgets('GuideSession back outside without boarding at the unplanned '
      'station replans from there in the requested mode', (tester) async {
    _api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepthMeters: 18);
    await walker.move(30);
    _api.reply = PlanResult(itineraries: [_walkFirst]);
    await walker.move(60, toDepthMeters: 0);

    expect(_api.plans, hasLength(2));
    final sent = _api.plans.last;
    expect(sent.originOnBoard, isFalse);
    expect(sent.segmentModes, [SegmentMode.bus]);
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['WALK']);
    await walker.close();
  });

  testWidgets('GuideSession back outside without boarding after an earlier '
      'train ride replans from there', (tester) async {
    _api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _start(tester, planned: _plannedAfterRail);
    walker.session.goToNextLeg();
    await walker.move(180, northMeters: 222, accuracyMeters: 5);
    await walker.move(60, toDepthMeters: 18);
    await walker.move(30);
    expect(_api.plans, hasLength(1));
    await walker.move(60, toDepthMeters: 0);

    expect(_api.plans, hasLength(2));
    expect(_api.plans.last.originOnBoard, isFalse);
    await walker.close();
  });
}

void _registerBoardedTests() {
  testWidgets('GuideSession on the train with one position back at the '
      'boarding station does not replan', (tester) async {
    _api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(60, toDepthMeters: 18);
    await walker.move(30);
    await walker.move(20, eastMeters: 400);
    await walker.move(40, eastMeters: 800, toDepthMeters: 0, accuracyMeters: 5);
    await walker.move(2, eastMeters: -1200);
    await walker.move(2, eastMeters: 1200);
    await walker.move(20, eastMeters: 400);

    expect(_api.plans, hasLength(1));
    await walker.close();
  });
}

void _registerElevatedStationTests() {
  testWidgets('GuideSession standing a minute on an elevated platform switches '
      'to the itinerary boarding there', (tester) async {
    _api
      ..station = _elevatedStation
      ..reply = PlanResult(itineraries: [_walkFirst, _railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(40, toDepthMeters: -14, accuracyMeters: 5);
    await walker.move(40, accuracyMeters: 5);
    expect(_api.plans, isEmpty);
    await walker.move(30, accuracyMeters: 5);

    expect(_api.plans.single.originOnBoard, isTrue);
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['SUBWAY']);
    await walker.close();
  });

  testWidgets('GuideSession back on the street without boarding at the '
      'elevated station replans from there', (tester) async {
    _api
      ..station = _elevatedStation
      ..reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(40, toDepthMeters: -14, accuracyMeters: 5);
    await walker.move(120, accuracyMeters: 5);
    expect(_api.plans, hasLength(1));
    await walker.move(60, toDepthMeters: 0, accuracyMeters: 5);

    expect(_api.plans, hasLength(2));
    expect(_api.plans.last.originOnBoard, isFalse);
    await walker.close();
  });
}

void _registerUnderElevatedStationTests() {
  testWidgets('GuideSession standing a minute on the street under an elevated '
      'platform keeps the planned route', (tester) async {
    _api
      ..station = _elevatedStation
      ..reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(120, accuracyMeters: 5);

    expect(_api.plans, isEmpty);
    await walker.close();
  });
}

void _registerClimbElsewhereTests() {
  testWidgets('GuideSession waiting on a deep platform just after stairs up to '
      'the street switches to the itinerary boarding there', (tester) async {
    _api.reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _start(tester);
    await walker.move(
      60,
      northMeters: 120,
      toDepthMeters: 5,
      accuracyMeters: 5,
    );
    await walker.move(25, northMeters: 30, toDepthMeters: 0, accuracyMeters: 5);
    await walker.move(60, northMeters: 72, accuracyMeters: 5);
    await walker.move(60, toDepthMeters: 18);
    await walker.move(30);

    expect(_api.plans.single.originOnBoard, isTrue);
    await walker.close();
  });

  testWidgets('GuideSession back on the street from an elevated platform of '
      'unknown height keeps the planned route', (tester) async {
    _api
      ..station = _unknownStation
      ..reply = PlanResult(itineraries: [_railFirst]);
    final walker = await _startAtEntrance(tester);
    await walker.move(30, toDepthMeters: -10, accuracyMeters: 5);
    await walker.move(40, northMeters: 40, accuracyMeters: 5);
    await walker.move(30, toDepthMeters: 0);
    await walker.move(90);

    expect(_api.plans, isEmpty);
    await walker.close();
  });
}

void _registerSurfaceTrainTests() {
  testWidgets('GuideSession leaving the bus stop on a surface train replans on '
      'board until a station is near', (tester) async {
    _api.onSurfaceTrack = true;
    final walker = await _startAtEntrance(tester);
    walker.session.goToNextLeg();
    await walker.move(90, northMeters: 1500, accuracyMeters: 12);
    expect(_api.plans, isNotEmpty);
    expect(_api.plans.map((plan) => plan.originOnBoard), everyElement(isTrue));
    expect(walker.session.tracker.legs.map((leg) => leg.mode), ['WALK', 'BUS']);

    _api.reply = PlanResult(itineraries: [_railFirst]);
    await walker.move(20, northMeters: 300, accuracyMeters: 12);
    expect(walker.session.tracker.current.mode, 'SUBWAY');
    await walker.close();
  });

  testWidgets('GuideSession on a surface train instead of walking to the bus '
      'stop replans only on board once it is confirmed', (tester) async {
    _api.onSurfaceTrack = true;
    final walker = await _startAtEntrance(tester);
    // 북쪽으로 가면 정류장에 닿아 버스 구간으로 넘어간다.
    await walker.move(
      180,
      northMeters: -3000,
      accuracyMeters: 12,
      positionGapSeconds: 1,
    );

    // 첫 요청만 열차로 확정되기 전의 도보 재탐색이고, 그 뒤 15번은 모두 열차 안에서 찾는다.
    expect(
      [for (final plan in _api.plans) plan.originOnBoard],
      [false, ...List.filled(15, true)],
    );
    await walker.close();
  });
}

void _registerPendingWalkReplanTests() {
  testWidgets(
    'GuideSession confirmed on a surface train while a walk replan is '
    'pending replans on board right after it',
    (tester) async {
      _api.onSurfaceTrack = true;
      final pending = _api.held = Completer<PlanResult>();
      final walker = await _startAtEntrance(tester);
      await walker.move(70, northMeters: -1200, accuracyMeters: 12);
      expect(_api.plans.single.originOnBoard, isFalse);

      _api.held = null;
      pending.complete(PlanResult(itineraries: [_walkFirst]));
      await walker.move(4, northMeters: -70, accuracyMeters: 12);
      expect(_api.plans.last.originOnBoard, isTrue);
      await walker.close();
    },
  );
}
