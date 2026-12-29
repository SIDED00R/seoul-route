import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_screen.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/plan/plan_request.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../support/guide_harness.dart';
import '../../support/polyline_encode.dart';

final _base = DateTime.now();

// 도보(37.5→37.501) → 따릉이(→37.505 대여소) → 도보(→37.506 정류장) → 버스(→37.52 도착지). 위도 0.001도 ≈ 111m.
final _itinerary = Itinerary(
  start: _formatMinuteText(0),
  end: _formatMinuteText(30),
  durationSeconds: 1800,
  transferCount: 0,
  walkDistanceMeters: 222,
  legs: [
    _makeLeg('WALK', '출발', '대여소A', 37.5, 37.501, 0, 2),
    _makeLeg('BICYCLE', '대여소A', '대여소B', 37.501, 37.505, 2, 8, rented: true),
    _makeLeg('WALK', '대여소B', '정류장', 37.505, 37.506, 8, 10),
    _makeLeg('BUS', '정류장', '도착지', 37.506, 37.52, 10, 30, transit: true),
  ],
);

// 반납한 곳(37.502, 127.002)에서 정류장까지 걷는 새 경로.
final _fresh = encodePolyline([
  const LatLng(37.502, 127.002),
  const LatLng(37.506, 127.0),
]);
final _freshReply = PlanResult(
  itineraries: [
    Itinerary(
      start: _formatMinuteText(5),
      end: _formatMinuteText(12),
      durationSeconds: 420,
      transferCount: 0,
      walkDistanceMeters: 500,
      legs: [
        Leg.fromJson({
          'mode': 'WALK',
          'duration_seconds': 420,
          'distance_meters': 500,
          'from_name': '현재 위치',
          'to_name': '정류장',
          'from_latitude': 37.502,
          'from_longitude': 127.002,
          'to_latitude': 37.506,
          'to_longitude': 127.0,
          'polyline': _fresh,
          'start': _formatMinuteText(5),
          'end': _formatMinuteText(12),
        }),
      ],
    ),
  ],
);

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: Place(
    name: '도착지',
    address: '',
    latitude: 37.52,
    longitude: 127.0,
  ),
);

late DateTime _clock;
late FakeGeolocator _geolocator;
late ReplanApi _api;

String _formatMinuteText(int minutes) =>
    _base.add(Duration(minutes: minutes)).toIso8601String();

Leg _makeLeg(
  String mode,
  String from,
  String to,
  double fromLatitude,
  double toLatitude,
  int startMinutes,
  int endMinutes, {
  bool rented = false,
  bool transit = false,
}) => Leg.fromJson({
  'mode': mode,
  'duration_seconds': (endMinutes - startMinutes) * 60.0,
  'distance_meters': (toLatitude - fromLatitude) * 111195,
  'from_name': from,
  'to_name': to,
  'from_latitude': fromLatitude,
  'from_longitude': 127.0,
  'to_latitude': toLatitude,
  'to_longitude': 127.0,
  'route': transit ? '146' : '',
  'rented_bike': rented,
  'transit_leg': transit,
  'polyline': encodePolyline([
    LatLng(fromLatitude, 127.0),
    LatLng(toLatitude, 127.0),
  ]),
  'start': _formatMinuteText(startMinutes),
  'end': _formatMinuteText(endMinutes),
});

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

  _registerManualReturnTests();
  _registerAutomaticReplanTests();
  _registerNoReplanTests();
}

Future<void> _push(WidgetTester tester, Position position) async {
  _clock = _clock.add(const Duration(seconds: 2));
  _geolocator.controller.add(position);
  await settle(tester);
}

/// 안내를 띄우고 따릉이 구간(index 1)까지 간다.
Future<GuideSession> _pumpOnBike(WidgetTester tester) async {
  await tester.pumpWidget(
    MaterialApp(
      home: GuideScreen(
        api: _api,
        request: _request,
        itinerary: _itinerary,
        speak: (_) async {},
        clock: () => _clock,
      ),
    ),
  );
  await settle(tester);
  await _push(tester, makePosition(37.5, 127.0));
  await _push(tester, makePosition(37.501, 127.0));
  return ActiveGuide.instance.current!;
}

Future<void> _leave(WidgetTester tester) async {
  ActiveGuide.instance.clear();
  await tester.pumpWidget(const SizedBox());
  await tester.pump(const Duration(seconds: 10));
}

/// 경로선에서 동쪽으로 176m, 대여소B 에서 330m 넘게 떨어진 자리에서 북쪽으로 초속 1.2m 로 걷는 표본을 count 개(2초 간격)
/// 넣는다.
Future<void> _walkAway(
  WidgetTester tester,
  int count, {
  double longitude = 127.002,
  double originLatitude = 37.502,
}) async {
  for (var i = 0; i < count; i++) {
    await _push(
      tester,
      makePosition(
        originLatitude + i * 2.4 / 111195,
        longitude,
        speedMetersPerSecond: 1.2,
      ),
    );
  }
}

void _registerManualReturnTests() {
  testWidgets('GuideSession returnBikeElsewhere on a bike leg replaces the '
      'bike leg and the walk after it with a walk from here', (tester) async {
    _api.reply = _freshReply;
    final session = await _pumpOnBike(tester);
    await _push(tester, makePosition(37.502, 127.002));
    await session.returnBikeElsewhere();
    await tester.pumpAndSettle();

    final sent = _api.plans.single;
    expect(sent.origin.latitude, 37.502);
    expect(sent.origin.longitude, 127.002);
    expect(sent.destination.name, '정류장');
    expect(sent.destination.latitude, 37.506);
    expect(sent.destination.longitude, 127.0);
    expect(sent.segmentModes, [SegmentMode.walk]);
    expect(session.tracker.legs.map((leg) => leg.mode), [
      'WALK',
      'WALK',
      'BUS',
    ]);
    expect(session.tracker.index, 1);
    expect(session.tracker.current.polyline, _fresh);

    await _leave(tester);
  });
}

void _registerAutomaticReplanTests() {
  testWidgets('GuideSession on a bike leg after walking away from the route '
      'and the station for over 90 seconds replaces the legs by itself', (
    tester,
  ) async {
    _api.reply = _freshReply;
    final session = await _pumpOnBike(tester);
    await _walkAway(tester, 47); // 92초
    await tester.pumpAndSettle();

    expect(_api.plans.single.destination.name, '정류장');
    expect(session.tracker.legs.map((leg) => leg.mode), [
      'WALK',
      'WALK',
      'BUS',
    ]);

    await _leave(tester);
  });
}

void _registerNoReplanTests() {
  // 끌고 가는 경우.
  testWidgets('GuideSession on a bike leg while moving slowly on the route '
      'line does not replace the legs', (tester) async {
    _api.reply = _freshReply;
    await _pumpOnBike(tester);
    await _walkAway(tester, 60, longitude: 127.0);
    await tester.pumpAndSettle();

    expect(_api.plans, isEmpty);

    await _leave(tester);
  });

  // 대여소B 150m 안(경로선에서는 88m).
  testWidgets('GuideSession on a bike leg while walking near the planned '
      'return station does not replace the legs', (tester) async {
    _api.reply = _freshReply;
    await _pumpOnBike(tester);
    await _walkAway(tester, 60, longitude: 127.001, originLatitude: 37.5045);
    await tester.pumpAndSettle();

    expect(_api.plans, isEmpty);

    await _leave(tester);
  });
}
