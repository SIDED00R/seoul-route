import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/api/client.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/models/itinerary.dart';
import 'package:seoul_route/models/place.dart';
import 'package:seoul_route/models/plan_request.dart';
import 'package:seoul_route/screens/guide_screen.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/polyline_encode.dart';

class _Geo extends GeolocatorPlatform {
  final controller = StreamController<Position>.broadcast();

  @override
  Future<LocationPermission> checkPermission() async =>
      LocationPermission.whileInUse;

  @override
  Future<bool> isLocationServiceEnabled() async => true;

  @override
  Stream<Position> getPositionStream({LocationSettings? locationSettings}) =>
      controller.stream;
}

class _Api extends ApiClient {
  _Api() : super(baseUrl: 'http://x', token: 't');

  final List<PlanRequest> plans = [];
  PlanResult reply = const PlanResult(itineraries: []);

  @override
  Future<String> startTrip() async => 'T1';

  @override
  Future<void> uploadTraces(String tripId, List samples) async {}

  @override
  Future<Map<String, dynamic>> endTrip(String tripId) async => const {};

  @override
  Future<PlanResult> plan(PlanRequest req) async {
    plans.add(req);
    return reply;
  }
}

Position _pos(double lat, double lon, {double speed = 0, double acc = 8}) =>
    Position(
      latitude: lat,
      longitude: lon,
      timestamp: DateTime.now(),
      accuracy: acc,
      altitude: 0,
      altitudeAccuracy: 0,
      heading: 0,
      headingAccuracy: 0,
      speed: speed,
      speedAccuracy: 0,
    );

final _base = DateTime.now();
String _t(int m) => _base.add(Duration(minutes: m)).toIso8601String();

Leg _leg(
  String mode,
  String from,
  String to,
  double fromLatitude,
  double toLatitude,
  int start,
  int end, {
  bool rented = false,
  bool transit = false,
}) => Leg(
  mode: mode,
  durationSeconds: (end - start) * 60.0,
  distanceMeters: (toLatitude - fromLatitude) * 111195,
  fromName: from,
  toName: to,
  fromLatitude: fromLatitude,
  fromLongitude: 127.0,
  toLatitude: toLatitude,
  toLongitude: 127.0,
  route: transit ? '146' : '',
  rentedBike: rented,
  transitLeg: transit,
  polyline: encodePolyline([
    LatLng(fromLatitude, 127.0),
    LatLng(toLatitude, 127.0),
  ]),
  start: _t(start),
  end: _t(end),
);

// 도보(37.5→37.501) → 따릉이(→37.505 대여소) → 도보(→37.506 정류장) → 버스(→37.52 도착지). 위도 0.001도 ≈ 111m.
final _itinerary = Itinerary(
  start: _t(0),
  end: _t(30),
  durationSeconds: 1800,
  transfers: 0,
  walkDistanceMeters: 222,
  legs: [
    _leg('WALK', '출발', '대여소A', 37.5, 37.501, 0, 2),
    _leg('BICYCLE', '대여소A', '대여소B', 37.501, 37.505, 2, 8, rented: true),
    _leg('WALK', '대여소B', '정류장', 37.505, 37.506, 8, 10),
    _leg('BUS', '정류장', '도착지', 37.506, 37.52, 10, 30, transit: true),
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
      start: _t(5),
      end: _t(12),
      durationSeconds: 420,
      transfers: 0,
      walkDistanceMeters: 500,
      legs: [
        Leg(
          mode: 'WALK',
          durationSeconds: 420,
          distanceMeters: 500,
          fromName: '현재 위치',
          toName: '정류장',
          fromLatitude: 37.502,
          fromLongitude: 127.002,
          toLatitude: 37.506,
          toLongitude: 127.0,
          route: '',
          rentedBike: false,
          transitLeg: false,
          polyline: _fresh,
          start: _t(5),
          end: _t(12),
        ),
      ],
    ),
  ],
);

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', lat: 37.5, lon: 127.0),
  destination: Place(name: '도착지', address: '', lat: 37.52, lon: 127.0),
);

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump();
  }
}

late DateTime clock;

void main() {
  const channel = MethodChannel('seoul_route/notification_permission');
  late _Geo geo;
  late _Api api;

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async => true);
    geo = _Geo();
    GeolocatorPlatform.instance = geo;
    api = _Api();
    clock = _base;
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
  });

  Future<void> push(WidgetTester tester, Position p) async {
    clock = clock.add(const Duration(seconds: 2));
    geo.controller.add(p);
    await _settle(tester);
  }

  /// 안내를 띄우고 따릉이 구간(index 1)까지 간다.
  Future<GuideSession> pumpOnBike(WidgetTester tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: GuideScreen(
          api: api,
          request: _request,
          itinerary: _itinerary,
          speak: (_) async {},
          clock: () => clock,
        ),
      ),
    );
    await _settle(tester);
    await push(tester, _pos(37.5, 127.0));
    await push(tester, _pos(37.501, 127.0));
    return ActiveGuide.instance.current!;
  }

  Future<void> leave(WidgetTester tester) async {
    ActiveGuide.instance.clear();
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 10));
  }

  /// 경로선에서 동쪽으로 176m, 대여소B 에서 330m 넘게 떨어진 자리에서 북쪽으로 초속 1.2m 로 걷는 표본을 n 개(2초 간격)
  /// 넣는다.
  Future<void> walkAway(
    WidgetTester tester,
    int n, {
    double lon = 127.002,
    double lat0 = 37.502,
  }) async {
    for (var i = 0; i < n; i++) {
      await push(tester, _pos(lat0 + i * 2.4 / 111195, lon, speed: 1.2));
    }
  }

  testWidgets('GuideSession returnBikeElsewhere on a bike leg replaces the '
      'bike leg and the walk after it with a walk from here', (tester) async {
    api.reply = _freshReply;
    final session = await pumpOnBike(tester);
    await push(tester, _pos(37.502, 127.002));
    await session.returnBikeElsewhere();
    await tester.pumpAndSettle();

    final sent = api.plans.single;
    expect(sent.origin.lat, 37.502);
    expect(sent.origin.lon, 127.002);
    expect(sent.destination.name, '정류장');
    expect(sent.destination.lat, 37.506);
    expect(sent.destination.lon, 127.0);
    expect(sent.segmentModes, [SegmentMode.walk]);
    expect(session.tracker.legs.map((l) => l.mode), ['WALK', 'WALK', 'BUS']);
    expect(session.tracker.index, 1);
    expect(session.tracker.current.polyline, _fresh);

    await leave(tester);
  });

  testWidgets('GuideSession on a bike leg after walking away from the route '
      'and the station for over 90 seconds replaces the legs by itself', (
    tester,
  ) async {
    api.reply = _freshReply;
    final session = await pumpOnBike(tester);
    await walkAway(tester, 47); // 92초
    await tester.pumpAndSettle();

    expect(api.plans.single.destination.name, '정류장');
    expect(session.tracker.legs.map((l) => l.mode), ['WALK', 'WALK', 'BUS']);

    await leave(tester);
  });

  // 끌고 가는 경우.
  testWidgets('GuideSession on a bike leg while moving slowly on the route '
      'line does not replace the legs', (tester) async {
    api.reply = _freshReply;
    await pumpOnBike(tester);
    await walkAway(tester, 60, lon: 127.0);
    await tester.pumpAndSettle();

    expect(api.plans, isEmpty);

    await leave(tester);
  });

  // 대여소B 150m 안(경로선에서는 88m).
  testWidgets('GuideSession on a bike leg while walking near the planned '
      'return station does not replace the legs', (tester) async {
    api.reply = _freshReply;
    await pumpOnBike(tester);
    await walkAway(tester, 60, lon: 127.001, lat0: 37.5045);
    await tester.pumpAndSettle();

    expect(api.plans, isEmpty);

    await leave(tester);
  });
}
