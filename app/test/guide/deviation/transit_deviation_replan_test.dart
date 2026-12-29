import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_screen.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/guide_store.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/plan/plan_request.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../support/guide_harness.dart';
import '../../support/polyline_encode.dart';

final _base = DateTime(2026, 11, 4, 14);

// 합성 좌표. 지하철은 37.5 를 따라 동쪽으로 약 4.4km(탑승 127.0 → 하차 127.05), 내려서 북쪽 도착지까지 걷는다.
final _itinerary = _makeItinerary([
  _makeLeg('SUBWAY', 37.5, 127.0, 37.5, 127.05, 0, 12, route: '2호선'),
  _makeLeg('WALK', 37.5, 127.05, 37.502, 127.05, 12, 15),
], 15);

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: Place(
    name: '도착지',
    address: '',
    latitude: 37.502,
    longitude: 127.05,
  ),
);

late FakeGeolocator _geolocator;
late ReplanApi _api;
late DateTime _clock;

String _formatMinuteText(int minutes) =>
    _base.add(Duration(minutes: minutes)).toIso8601String();

Leg _makeLeg(
  String mode,
  double fromLatitude,
  double fromLongitude,
  double toLatitude,
  double toLongitude,
  int startMinutes,
  int endMinutes, {
  String route = '',
  bool inStation = false,
  List<Map<String, dynamic>> laterStops = const [],
}) => Leg.fromJson({
  'mode': mode,
  'duration_seconds': (endMinutes - startMinutes) * 60,
  'distance_meters': 0,
  'from_name': '출발',
  'to_name': 'Destination',
  'from_latitude': fromLatitude,
  'from_longitude': fromLongitude,
  'to_latitude': toLatitude,
  'to_longitude': toLongitude,
  'route': route,
  'transit_leg': mode != 'WALK',
  'in_station': inStation,
  'later_stops': laterStops,
  'polyline': encodePolyline([
    LatLng(fromLatitude, fromLongitude),
    LatLng(toLatitude, toLongitude),
  ]),
  'start': _formatMinuteText(startMinutes),
  'end': _formatMinuteText(endMinutes),
});

Itinerary _makeItinerary(List<Leg> legs, int endMinutes) => Itinerary.fromJson({
  'start': _formatMinuteText(0),
  'end': _formatMinuteText(endMinutes),
  'duration_seconds': endMinutes * 60,
  'legs': [for (final leg in legs) leg.raw],
});

/// 첫 도보(남쪽에서 출입구 37.4995 까지) → 승강장(37.5,127.0)에서 동쪽으로 가는 지하철 또는 버스 → 도보.
Itinerary _makeWalkToBoardItinerary(String mode) => _makeItinerary([
  _makeLeg('WALK', 37.497, 127.0, 37.4995, 127.0, 0, 5),
  _makeLeg(mode, 37.5, 127.0, 37.5, 127.05, 5, 17, route: '2호선'),
  _makeLeg('WALK', 37.5, 127.05, 37.502, 127.05, 17, 20),
], 20);

/// 서버 응답처럼 출발 이름이 "Origin" 인, 중간 역에서 도착지까지 걷는 여정(도착 40분).
PlanResult _makeWalkFromMidStationReply() => PlanResult(
  itineraries: [
    _makeItinerary([
      Leg.fromJson({
        'mode': 'WALK',
        'duration_seconds': 2040,
        'distance_meters': 2400,
        'from_name': 'Origin',
        'to_name': 'Destination',
        'from_latitude': 37.5,
        'from_longitude': 127.0214,
        'to_latitude': 37.502,
        'to_longitude': 127.05,
        'polyline': encodePolyline([
          const LatLng(37.5, 127.0214),
          const LatLng(37.502, 127.05),
        ]),
        'start': _formatMinuteText(6),
        'end': _formatMinuteText(40),
      }),
    ], 40),
  ],
);

void main() {
  const channel = MethodChannel('seoul_route/notification_permission');

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async => true);
    _geolocator = FakeGeolocator();
    GeolocatorPlatform.instance = _geolocator;
    _api = ReplanApi();
    _clock = _base;
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
  });

  _registerGetOffElsewhereReplanTests();
  _registerReplannedSaveTests();
  _registerViaRequestTests();
  _registerFarFromLineReplanTests();
  _registerPastAlightingStationTests();
  _registerMissedStopTests();
  _registerMissedStopWalkReplanTests();
  _registerMissedTransferTests();
  _registerStayOnTrainTests();
  _registerResumedWalkTests();
  _registerGoToNextLegTests();
  _registerGoToPreviousLegTests();
  _registerUnplannedTrainAfterNextLegTests();
  _registerFirstWalkUnplannedTrainTests();
  _registerStayViaRidingTests();
  _registerBusWalkTests();
  _registerStationPassageTests();
}

Future<GuideSession> _start(
  WidgetTester tester, {
  Itinerary? itinerary,
  PlanRequest request = _request,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      home: GuideScreen(
        api: _api,
        request: request,
        itinerary: itinerary ?? _itinerary,
        speak: (_) async {},
        clock: () => _clock,
      ),
    ),
  );
  await settle(tester);
  return ActiveGuide.instance.current!;
}

/// seconds 초 뒤 위치를 넣는다.
Future<void> _feedPositionAt(
  WidgetTester tester,
  int seconds,
  double latitude,
  double longitude,
) async {
  _clock = _base.add(Duration(seconds: seconds));
  _geolocator.controller.add(makePosition(latitude, longitude));
  await settle(tester);
}

/// 중간 역(탑승역에서 약 1.8km)에서 내려 20초마다 동쪽으로 25m 씩 걷는다(지하철 바로 위 길).
Future<void> _walkAfterAlighting(WidgetTester tester) async {
  for (var i = 0; i <= 5; i++) {
    await _feedPositionAt(tester, 300 + i * 20, 37.5, 127.02 + i * 0.000284);
  }
  await tester.pumpAndSettle();
}

/// 같은 자리 표본을 6초마다 count 번 넣는다.
Future<void> _stayAt(
  WidgetTester tester,
  int fromSeconds,
  double latitude,
  double longitude, {
  required int count,
}) async {
  for (var i = 0; i < count; i++) {
    await _feedPositionAt(tester, fromSeconds + i * 6, latitude, longitude);
  }
  await tester.pumpAndSettle();
}

Future<void> _close(WidgetTester tester) async {
  ActiveGuide.instance.clear();
  await tester.pumpWidget(const SizedBox());
  await tester.pump(const Duration(seconds: 10));
}

void _registerGetOffElsewhereReplanTests() {
  testWidgets('GuideSession on a subway leg after getting off at another '
      'station and walking replans from here and keeps the ridden leg', (
    tester,
  ) async {
    _api.reply = _makeWalkFromMidStationReply();
    final session = await _start(tester);
    await _walkAfterAlighting(tester);

    final sent = _api.plans.single;
    expect(sent.originOnBoard, isFalse);
    expect(sent.origin.latitude, 37.5);
    expect(sent.destination.name, '도착지');
    expect(session.tracker.legs.map((leg) => leg.mode), ['SUBWAY', 'WALK']);
    expect(session.tracker.index, 1);
    // 서버가 준 "Origin" 을 안내 요청 지점 이름으로 바꿔 보여 주지 않는다.
    expect(session.tracker.current.fromName, '현재 위치');
    expect(session.tracker.shift, Duration.zero);
    expect(session.arrival, DateTime(2026, 11, 4, 14, 40));

    await _close(tester);
  });
}

void _registerReplannedSaveTests() {
  // 앱이 죽었다 다시 켜져도 다시 찾은 여정으로 이어받는다.
  testWidgets('GuideSession on a subway leg after replanning the rest of the '
      'trip saves the replanned legs and arrival', (tester) async {
    _api.reply = _makeWalkFromMidStationReply();
    await _start(tester);
    await _walkAfterAlighting(tester);

    final saved = await const GuideStore().load(now: _clock);
    expect(saved!.arrival, DateTime(2026, 11, 4, 14, 40));
    expect(saved.legs.last.fromName, '현재 위치');
    expect(saved.legIndex, 1);

    await _close(tester);
  });
}

void _registerViaRequestTests() {
  testWidgets('GuideSession on a subway leg with a via in the request does '
      'not replan', (tester) async {
    await _start(
      tester,
      request: const PlanRequest(
        origin: Place(
          name: '출발',
          address: '',
          latitude: 37.5,
          longitude: 127.0,
        ),
        destination: Place(
          name: '도착지',
          address: '',
          latitude: 37.502,
          longitude: 127.05,
        ),
        via: [
          Place(name: '경유', address: '', latitude: 37.5, longitude: 127.03),
        ],
      ),
    );
    await _walkAfterAlighting(tester);

    expect(_api.plans, isEmpty);

    await _close(tester);
  });
}

void _registerFarFromLineReplanTests() {
  testWidgets('GuideSession on a subway leg far from the route line at train '
      'speed replans as on board and picks the itinerary boarding there', (
    tester,
  ) async {
    _api.reply = _buildBoardingHereReplan();
    final session = await _start(tester);
    await _feedPositionAt(tester, 60, 37.5, 127.01); // 경로선 위(탑승역 근처)
    await _feedPositionAt(
      tester,
      180,
      37.507,
      127.02,
    ); // 북동쪽 1.2km 역, 경로선에서 약 780m
    await _feedPositionAt(tester, 186, 37.507, 127.02); // 같은 역에서 한 번 더
    await tester.pumpAndSettle();

    expect(_api.plans.single.originOnBoard, isTrue);
    expect(session.tracker.current.route, '5호선');
    expect(session.tracker.legs.length, 2);
    expect(session.tracker.index, 0); // 계획한 지하철 구간부터 갈아 끼운다
    expect(session.arrival, DateTime(2026, 11, 4, 14, 17));

    await _close(tester);
  });
}

PlanResult _buildBoardingHereReplan() => PlanResult(
  itineraries: [
    _makeItinerary([
      _makeLeg('WALK', 37.507, 127.02, 37.502, 127.05, 5, 30),
    ], 30),
    _makeItinerary([
      _makeLeg('SUBWAY', 37.507, 127.02, 37.503, 127.05, 5, 15, route: '5호선'),
      _makeLeg('WALK', 37.503, 127.05, 37.502, 127.05, 15, 17),
    ], 17),
  ],
);

void _registerPastAlightingStationTests() {
  testWidgets('GuideSession on the walk after a subway while the train keeps '
      'going past the alighting station replans as on board', (tester) async {
    _api.reply = PlanResult(
      itineraries: [
        _makeItinerary([
          _makeLeg('SUBWAY', 37.5, 127.062, 37.5, 127.05, 5, 7, route: '2호선'),
          _makeLeg('WALK', 37.5, 127.05, 37.502, 127.05, 7, 10),
        ], 10),
      ],
    );
    final session = await _start(tester);
    await _feedPositionAt(
      tester,
      600,
      37.5,
      127.0499,
    ); // 하차역 정차(40m 안) — 내려서 걷는 구간으로 넘어간다
    await _feedPositionAt(
      tester,
      690,
      37.5,
      127.062,
    ); // 내리지 않고 다음 역(동쪽 약 1km)까지 갔다
    await _feedPositionAt(tester, 696, 37.5, 127.062);
    await tester.pumpAndSettle();

    expect(_api.plans.single.originOnBoard, isTrue);
    expect(session.tracker.legs.map((leg) => leg.mode), [
      'SUBWAY',
      'SUBWAY',
      'WALK',
    ]);
    expect(session.tracker.index, 1);

    await _close(tester);
  });
}

/// 하차역 뒤에 열차가 서는 역을 아는 _itinerary.
Itinerary _buildWithLaterStops() => _makeItinerary([
  _makeLeg(
    'SUBWAY',
    37.5,
    127.0,
    37.5,
    127.05,
    0,
    12,
    route: '2호선',
    laterStops: const [
      {'name': '다음', 'latitude': 37.5, 'longitude': 127.066},
      {'name': '다다음', 'latitude': 37.5, 'longitude': 127.08},
    ],
  ),
  _makeLeg('WALK', 37.5, 127.05, 37.502, 127.05, 12, 15),
], 15);

/// 하차역(127.05)에서 동쪽으로 약 1.4km 인 다음 역에서 되돌아오는 여정.
PlanResult _buildBackFromNextStationReplan() => PlanResult(
  itineraries: [
    _makeItinerary([
      _makeLeg('SUBWAY', 37.5, 127.066, 37.5, 127.05, 15, 17, route: '2호선'),
      _makeLeg('WALK', 37.5, 127.05, 37.502, 127.05, 17, 20),
    ], 20),
  ],
);

/// 하차역에 섰다가 내리지 않고, 역 사이(하차역에서 약 575m)까지 6초 간격 표본이 두 번 잡힌다.
Future<void> _ridePastAlightingStation(WidgetTester tester) async {
  await _feedPositionAt(tester, 600, 37.5, 127.0499);
  await _feedPositionAt(tester, 660, 37.5, 127.0555);
  await _feedPositionAt(tester, 666, 37.5, 127.0565);
}

void _registerMissedStopTests() {
  testWidgets('GuideSession carried past the alighting station replans once '
      'from the next station the train stops at', (tester) async {
    _api.reply = _buildBackFromNextStationReplan();
    final session = await _start(tester, itinerary: _buildWithLaterStops());
    await _ridePastAlightingStation(tester);
    // 새 여정의 첫 역까지 마저 타고 가 1분 넘게 서 있어도 다시 찾지 않는다.
    await _feedPositionAt(tester, 700, 37.5, 127.0625);
    await _stayAt(tester, 730, 37.5, 127.066, count: 4);

    expect(_api.plans.single.originOnBoard, isTrue);
    expect(_api.plans.single.origin.longitude, 127.066);
    expect(session.status, contains('다음역'));

    await _close(tester);
  });

  testWidgets('GuideSession carried past the alighting station without a '
      'station nearby replans again at the next station', (tester) async {
    final session = await _start(tester);
    await _ridePastAlightingStation(tester);
    expect(_api.plans.length, 1); // 역이 300m 안에 없어 서버가 빈 결과를 준다

    _api.reply = _buildBackFromNextStationReplan();
    await _stayAt(tester, 720, 37.5, 127.066, count: 1);

    expect(_api.plans.length, 2);
    expect(_api.plans.last.originOnBoard, isTrue);
    expect(session.tracker.current.fromLongitude, 127.066);

    await _close(tester);
  });
}

void _registerMissedStopWalkReplanTests() {
  testWidgets('GuideSession carried past the alighting station right after a '
      'walk replan on the platform replans as on board within a minute', (
    tester,
  ) async {
    await _start(tester, itinerary: _buildWithLaterStops());
    await _feedPositionAt(tester, 600, 37.5, 127.0499);
    await _stayAt(tester, 606, 37.5, 127.051, count: 5); // 도보 경로에서 약 90m
    expect(_api.plans.single.originOnBoard, isFalse);

    await _feedPositionAt(tester, 660, 37.5, 127.0555);
    await _feedPositionAt(tester, 666, 37.5, 127.0565);
    await tester.pumpAndSettle();

    expect(_api.plans.length, 2);
    expect(_api.plans.last.originOnBoard, isTrue);

    await _close(tester);
  });

  testWidgets('GuideSession riding to the next station to walk from there '
      'does not replan the walk on the train', (tester) async {
    _api.reply = PlanResult(
      itineraries: [
        _makeItinerary([
          _makeLeg('WALK', 37.5, 127.066, 37.502, 127.066, 15, 20),
        ], 20),
      ],
    );
    await _start(tester, itinerary: _buildWithLaterStops());
    await _ridePastAlightingStation(tester);
    await _stayAt(tester, 730, 37.5, 127.06, count: 6);

    expect(_api.plans.length, 1);

    await _close(tester);
  });
}

void _registerMissedTransferTests() {
  // 환승역에 선 동안 흔들린 표본이 통로 끝에 들어 구간이 갈아탈 4호선까지 넘어간 뒤, 내리지 않고 계속 간다.
  testWidgets('GuideSession carried past the transfer station after moving on '
      'to the next line replans from the next station', (tester) async {
    final session = await _start(
      tester,
      itinerary: _makeItinerary([
        _buildWithLaterStops().legs.first,
        _makeLeg('WALK', 37.5, 127.05, 37.5, 127.051, 12, 14, inStation: true),
        _makeLeg('SUBWAY', 37.5, 127.051, 37.54, 127.051, 14, 22, route: '4호선'),
      ], 22),
    );
    await _feedPositionAt(tester, 600, 37.5, 127.0499);
    await _feedPositionAt(tester, 604, 37.5, 127.0509);
    expect(session.tracker.current.route, '4호선');

    await _feedPositionAt(tester, 654, 37.5, 127.0565);
    await _feedPositionAt(tester, 660, 37.5, 127.0575);
    await tester.pumpAndSettle();

    expect(_api.plans.single.origin.longitude, 127.066);

    await _close(tester);
  });
}

/// 하차역 다음 역에서 그 열차를 타고 한 정거장 더 가는 여정. 출발 시각은 열차가 다음 역에 닿기 전이다.
PlanResult _buildStayOnTrainReplan() => PlanResult(
  itineraries: [
    _makeItinerary([
      Leg.fromJson({
        'mode': 'SUBWAY',
        'transit_leg': true,
        'route': '2호선',
        'duration_seconds': 120,
        'distance_meters': 1235,
        'from_name': '다음',
        'to_name': '다다음',
        'from_latitude': 37.5,
        'from_longitude': 127.066,
        'to_latitude': 37.5,
        'to_longitude': 127.08,
        'polyline': encodePolyline(const [
          LatLng(37.5, 127.066),
          LatLng(37.5, 127.08),
        ]),
        'start': _formatMinuteText(11),
        'end': _formatMinuteText(13),
      }),
    ], 13),
  ],
);

void _registerStayOnTrainTests() {
  testWidgets('GuideSession staying on the train past the missed station '
      'counts the next station until the train passes it', (tester) async {
    _api.reply = _buildStayOnTrainReplan();
    final session = await _start(tester, itinerary: _buildWithLaterStops());
    await _ridePastAlightingStation(tester);
    await _feedPositionAt(tester, 690, 37.5, 127.06);
    expect(session.status, contains('다다음역'));
    expect(session.instruction.headline, contains('2정거장'));

    await _feedPositionAt(tester, 760, 37.5, 127.068);
    expect(session.instruction.cueKey, endsWith(':alight'));

    await _close(tester);
  });
}

void _registerResumedWalkTests() {
  testWidgets('GuideSession resumed on the walk after a subway while walking '
      'far from the planned route replans on foot, not as on board', (
    tester,
  ) async {
    final session = GuideSession.resume(
      GuideSnapshot(
        tripId: 'T1',
        request: _request,
        itinerary: _itinerary,
        legs: _itinerary.legs,
        legIndex: 1,
        shift: Duration.zero,
        startedAt: _base,
      ),
      api: _api,
      speak: (_) async {},
    );
    ActiveGuide.instance.set(session);
    unawaited(session.start());
    await tester.pumpWidget(MaterialApp(home: GuideScreen.resume(session)));
    await settle(tester);
    // 계획 경로(지하철 경로선·도보 구간)에서 북쪽으로 약 560m 떨어진 곳
    await _stayAt(tester, 0, 37.507, 127.05, count: 6);

    expect(_api.plans.single.originOnBoard, isFalse);
    expect(_api.plans.single.segmentModes, [SegmentMode.walk]);

    await _close(tester);
  });
}

void _registerGoToNextLegTests() {
  testWidgets('GuideSession moved to a subway leg by goToNextLeg far from the '
      'station does not take samples there for another train', (tester) async {
    final session = await _start(
      tester,
      itinerary: _makeItinerary([
        _makeLeg('WALK', 37.49, 127.0, 37.5, 127.0, 0, 13),
        _makeLeg('SUBWAY', 37.5, 127.0, 37.5, 127.05, 13, 22, route: '2호선'),
        _makeLeg('WALK', 37.5, 127.05, 37.502, 127.05, 22, 25),
      ], 25),
    );
    await _feedPositionAt(tester, 10, 37.49, 127.0); // 역에서 약 1.1km, 첫 도보 구간 시작점
    session.goToNextLeg();
    await settle(tester);
    await _feedPositionAt(tester, 12, 37.49, 127.0);
    await _feedPositionAt(tester, 14, 37.49, 127.0);
    await tester.pumpAndSettle();

    expect(session.tracker.current.mode, 'SUBWAY');
    expect(_api.plans, isEmpty);

    await _close(tester);
  });
}

void _registerGoToPreviousLegTests() {
  testWidgets('GuideSession moved back to a subway leg by goToPreviousLeg '
      'far from the station does not take samples there for another train', (
    tester,
  ) async {
    final session = await _start(tester);
    session.goToNextLeg(); // 내려서 걷는 구간으로
    await settle(tester);
    await _feedPositionAt(
      tester,
      600,
      37.507,
      127.05,
    ); // 탑승역에서 약 4.4km, 계획 경로에서 약 560m
    session.goToPreviousLeg();
    await settle(tester);
    await _feedPositionAt(tester, 602, 37.507, 127.05);
    await _feedPositionAt(tester, 604, 37.507, 127.05);
    await tester.pumpAndSettle();

    expect(session.tracker.current.mode, 'SUBWAY');
    expect(_api.plans, isEmpty);

    await _close(tester);
  });
}

void _registerUnplannedTrainAfterNextLegTests() {
  testWidgets('GuideSession moved to a subway leg by goToNextLeg far from the '
      'station replans as on board when an unplanned train carries it away', (
    tester,
  ) async {
    _api.reply = _buildSevenLineReplan();
    final session = await _start(
      tester,
      itinerary: _makeWalkToBoardItinerary('SUBWAY'),
    );
    await _feedPositionAt(tester, 10, 37.49, 127.0); // 승강장에서 약 1.1km
    session.goToNextLeg();
    await settle(tester);
    await _feedPositionAt(tester, 12, 37.49, 127.0);
    await _feedPositionAt(tester, 14, 37.49, 127.0);
    await _feedPositionAt(
      tester,
      200,
      37.49,
      126.98,
    ); // 3분 뒤 서쪽 1.8km(계획 지하철 경로선에서 2km)
    await _feedPositionAt(tester, 202, 37.49, 126.98);
    await tester.pumpAndSettle();

    expect(_api.plans.single.originOnBoard, isTrue);
    expect(session.tracker.current.route, '7호선');

    await _close(tester);
  });
}

PlanResult _buildSevenLineReplan() => PlanResult(
  itineraries: [
    _makeItinerary([
      _makeLeg('SUBWAY', 37.49, 126.98, 37.503, 127.05, 5, 25, route: '7호선'),
    ], 25),
  ],
);

void _registerFirstWalkUnplannedTrainTests() {
  testWidgets('GuideSession on the first walk to a subway when an unplanned '
      'train carries it away replans as on board from the walk', (
    tester,
  ) async {
    _api.reply = _buildFiveLineReplan();
    final session = await _start(
      tester,
      itinerary: _makeWalkToBoardItinerary('SUBWAY'),
    );
    await _feedPositionAt(tester, 10, 37.497, 127.0); // 첫 도보 시작점
    await _feedPositionAt(
      tester,
      130,
      37.509,
      127.0,
    ); // 북쪽 1.3km 역, 계획 경로(도보·지하철)에서 약 1km
    await _feedPositionAt(tester, 132, 37.509, 127.0);
    await tester.pumpAndSettle();

    expect(_api.plans.single.originOnBoard, isTrue);
    expect(session.tracker.index, 0); // 첫 도보부터 갈아 끼운다
    expect(session.tracker.current.route, '5호선');
    expect(session.tracker.legs.length, 2);

    await _close(tester);
  });
}

PlanResult _buildFiveLineReplan() => PlanResult(
  itineraries: [
    _makeItinerary([
      _makeLeg('SUBWAY', 37.509, 127.0, 37.503, 127.05, 5, 15, route: '5호선'),
      _makeLeg('WALK', 37.503, 127.05, 37.502, 127.05, 15, 17),
    ], 17),
  ],
);

void _registerStayViaRidingTests() {
  testWidgets('GuideSession on the walk to a stay via when already riding '
      'the next subway advances to the subway leg without staying', (
    tester,
  ) async {
    final session = await _start(
      tester,
      request: _buildStayViaRequest(),
      itinerary: _buildStayViaItinerary(),
    );
    await _feedPositionAt(tester, 10, 37.5, 127.0); // 승강장 — 도보 끝(경유지)에서 55m
    await _feedPositionAt(tester, 150, 37.50045, 127.016);
    await _feedPositionAt(tester, 152, 37.50045, 127.016);
    await tester.pumpAndSettle();

    expect(session.tracker.index, 1);
    expect(session.staying, isFalse);

    await _close(tester);
  });
}

PlanRequest _buildStayViaRequest() => const PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.497, longitude: 127.0),
  destination: Place(
    name: '도착지',
    address: '',
    latitude: 37.502,
    longitude: 127.05,
  ),
  via: [Place(name: '경유역', address: '', latitude: 37.5, longitude: 127.0)],
  viaStayMinutes: [30],
);

Itinerary _buildStayViaItinerary() => _makeItinerary([
  Leg.fromJson({
    'mode': 'WALK',
    'duration_seconds': 120,
    'distance_meters': 280,
    'from_name': '출발',
    'to_name': '경유역',
    'from_latitude': 37.497,
    'from_longitude': 127.0,
    'to_latitude': 37.4995,
    'to_longitude': 127.0,
    'polyline': encodePolyline([
      const LatLng(37.497, 127.0),
      const LatLng(37.4995, 127.0),
    ]),
    'start': _formatMinuteText(0),
    'end': _formatMinuteText(2),
    'stay_via': 1,
    'stay_seconds': 1800,
  }),
  _makeLeg('SUBWAY', 37.5, 127.0, 37.5, 127.05, 2, 17, route: '2호선'),
  _makeLeg('WALK', 37.5, 127.05, 37.502, 127.05, 17, 20),
], 20);

void _registerBusWalkTests() {
  testWidgets('GuideSession on the walk to a bus when moving away fast does '
      'not replan as on board', (tester) async {
    final session = await _start(
      tester,
      itinerary: _makeWalkToBoardItinerary('BUS'),
    );
    await _feedPositionAt(tester, 10, 37.497, 127.0);
    await _feedPositionAt(tester, 130, 37.509, 127.0);
    await _feedPositionAt(tester, 132, 37.509, 127.0);
    await tester.pumpAndSettle();

    expect(_api.plans, isEmpty);
    expect(session.tracker.index, 0);

    await _close(tester);
  });

  testWidgets('GuideSession on the walk from a bus to a subway when the bus '
      'carries it away does not replan as on board', (tester) async {
    final session = await _start(
      tester,
      itinerary: _makeItinerary([
        _makeLeg('BUS', 37.497, 126.98, 37.497, 127.0, 0, 0, route: '버스'),
        ..._makeWalkToBoardItinerary('SUBWAY').legs,
      ], 20),
    );
    await _feedPositionAt(tester, 5, 37.497, 127.0); // 하차 정류장 — 도보로 넘어간다
    // 내리지 않은 버스가 남쪽으로 약 7m/s — 도보·지하철 경로선에서 500m 넘게 벗어난다
    await _feedPositionAt(tester, 70, 37.4925, 127.0);
    await _feedPositionAt(tester, 72, 37.49237, 127.0);
    await _feedPositionAt(tester, 74, 37.49224, 127.0);
    await tester.pumpAndSettle();

    expect(session.tracker.index, 1);
    expect(_api.plans.where((request) => request.originOnBoard), isEmpty);

    await _close(tester);
  });
}

void _registerStationPassageTests() {
  // 통로에서 동쪽으로 약 120m 떨어진 자리가 6초마다 여덟 번(도보 이탈 기준은 60m 5회).
  testWidgets('GuideSession in a station transfer passage with positions '
      '120 m off the passage does not replan', (tester) async {
    final session = await _start(
      tester,
      itinerary: _makeItinerary([
        _makeLeg('SUBWAY', 37.5, 127.0, 37.5, 127.02, 0, 8, route: '4호선'),
        _makeLeg('WALK', 37.5, 127.02, 37.5009, 127.02, 8, 11, inStation: true),
        _makeLeg(
          'SUBWAY',
          37.5009,
          127.02,
          37.5009,
          127.06,
          11,
          20,
          route: '2호선',
        ),
      ], 20),
    );
    await _feedPositionAt(tester, 480, 37.5, 127.0199); // 환승역 도착 — 환승 통로로 넘어간다
    await _stayAt(tester, 486, 37.5004, 127.0214, count: 8);

    expect(session.tracker.current.inStation, isTrue);
    expect(_api.plans, isEmpty);

    await _close(tester);
  });
}
