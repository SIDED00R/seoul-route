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

  /// 응답을 붙잡아 두고 테스트가 순서를 정한다.
  Completer<PlanResult>? held;
  bool fail = false;

  @override
  Future<String> startTrip() async => 'T1';

  @override
  Future<void> uploadTraces(String tripId, List samples) async {}

  @override
  Future<Map<String, dynamic>> endTrip(String tripId) async => const {};

  @override
  Future<PlanResult> plan(PlanRequest req) async {
    plans.add(req);
    if (fail) throw ApiException(502, '서버 없음');
    final h = held;
    return h == null ? reply : h.future;
  }
}

Position _pos(double lat, double lon, {double acc = 8}) => Position(
  latitude: lat,
  longitude: lon,
  timestamp: DateTime.now(),
  accuracy: acc,
  altitude: 0,
  altitudeAccuracy: 0,
  heading: 0,
  headingAccuracy: 0,
  speed: 0,
  speedAccuracy: 0,
);

final _base = DateTime.now();
String _t(int m) => _base.add(Duration(minutes: m)).toIso8601String();

// 37.5 에서 북쪽으로 곧게 가는 도보. 위도 0.001도 ≈ 111m.
final _planned = encodePolyline([
  const LatLng(37.5, 127.0),
  const LatLng(37.502, 127.0),
]);

// 다시 찾은 경로는 동쪽으로 돈다.
final _fresh = encodePolyline([
  const LatLng(37.5, 127.002),
  const LatLng(37.502, 127.0),
]);

Leg _leg(
  String polyline, {
  required String name,
  String mode = 'WALK',
  double fromLatitude = 37.5,
  double toLatitude = 37.502,
}) => Leg(
  mode: mode,
  durationSeconds: 300,
  distanceMeters: 222,
  fromName: 'Origin',
  toName: name,
  fromLatitude: fromLatitude,
  fromLongitude: 127.0,
  toLatitude: toLatitude,
  toLongitude: 127.0,
  route: '',
  rentedBike: mode == 'BICYCLE',
  transitLeg: false,
  polyline: polyline,
  start: _t(0),
  end: _t(5),
);

Itinerary _itinerary(List<Leg> legs) => Itinerary(
  start: _t(0),
  end: _t(10),
  durationSeconds: 600,
  transfers: 0,
  walkDistanceMeters: 444,
  legs: legs,
);

/// 도보 한 구간(37.5 → 37.502).
Itinerary _oneWalk() => _itinerary([_leg(_planned, name: '도착지')]);

/// 도보 두 구간. 첫 구간 끝(37.502,127.0)에 닿으면 자동으로 둘째로 넘어간다.
Itinerary _twoWalks() => _itinerary([
  _leg(_planned, name: '중간'),
  _leg(
    encodePolyline([const LatLng(37.502, 127.0), const LatLng(37.504, 127.0)]),
    name: '도착지',
    fromLatitude: 37.502,
    toLatitude: 37.504,
  ),
]);

/// 동쪽으로 도는 한 구간짜리 다시 찾기 응답.
PlanResult _detour(String name) => PlanResult(
  itineraries: [
    _itinerary([_leg(_fresh, name: name)]),
  ],
);

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', lat: 37.5, lon: 127.0),
  destination: Place(name: '도착지', address: '', lat: 37.502, lon: 127.0),
);

// 첫 구간 경로선에서 동쪽으로 약 176m 떨어진 자리. 연속 5회면 이탈로 본다.
Position _offFirstLeg() => _pos(37.501, 127.002);

// 둘째 구간 경로선에서 동쪽으로 약 176m 떨어진 자리.
Position _offSecondLeg() => _pos(37.503, 127.002);

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump();
  }
}

void main() {
  const channel = MethodChannel('seoul_route/notification_permission');
  late _Geo geo;
  late _Api api;
  late DateTime clock;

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

  /// count 번 같은 자리 표본을 넣는다.
  Future<void> push(WidgetTester tester, Position p, {int count = 1}) async {
    for (var i = 0; i < count; i++) {
      geo.controller.add(p);
      await _settle(tester);
    }
  }

  /// 안내를 시작하고 출발지 표본 하나를 넣는다.
  Future<GuideSession> start(WidgetTester tester, Itinerary itinerary) async {
    await tester.pumpWidget(
      MaterialApp(
        home: GuideScreen(
          api: api,
          request: _request,
          itinerary: itinerary,
          speak: (_) async {},
          clock: () => clock,
        ),
      ),
    );
    await _settle(tester);
    await push(tester, _pos(37.5, 127.0));
    return ActiveGuide.instance.current!;
  }

  /// 안내는 화면과 별개로 살아 있어(10초 타이머) 테스트 끝에 치운다.
  Future<void> finish(WidgetTester tester) async {
    await tester.pumpAndSettle();
    ActiveGuide.instance.clear();
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 10));
  }

  /// 첫 구간에서 벗어나 다시 찾는 응답을 기다리는 사이 둘째 구간으로 넘기고, 그 뒤에 응답을 준다.
  Future<GuideSession> answerAfterLegChange(WidgetTester tester) async {
    final hold = Completer<PlanResult>();
    api.held = hold;
    final session = await start(tester, _twoWalks());
    await push(tester, _offFirstLeg(), count: 5);
    session.nextLeg();
    await _settle(tester);
    hold.complete(_detour('중간'));
    await tester.pumpAndSettle();
    api.held = null;
    return session;
  }

  testWidgets('GuideSession on a walk leg after 5 samples off the route '
      'replans on foot to the leg end and swaps the leg', (tester) async {
    api.reply = _detour('도착지');
    final session = await start(tester, _oneWalk());
    await push(tester, _offFirstLeg(), count: 5);
    await tester.pumpAndSettle();

    final sent = api.plans.single;
    expect(sent.origin.lat, 37.501);
    expect(sent.origin.lon, 127.002);
    expect(sent.destination.name, '도착지');
    expect(sent.destination.lat, 37.502);
    expect(sent.destination.lon, 127.0);
    expect(sent.segmentModes, [SegmentMode.walk]);
    expect(session.tracker.current.polyline, _fresh);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg with 51 m accuracy samples off the '
      'route does not replan', (tester) async {
    await start(tester, _oneWalk());
    await push(tester, _pos(37.501, 127.002, acc: 51), count: 8);
    await tester.pumpAndSettle();

    expect(api.plans, isEmpty);

    await finish(tester);
  });

  testWidgets('GuideSession on a bike leg off the route does not replan', (
    tester,
  ) async {
    await start(
      tester,
      _itinerary([_leg(_planned, name: '도착지', mode: 'BICYCLE')]),
    );
    await push(tester, _offFirstLeg(), count: 8);
    await tester.pumpAndSettle();

    expect(api.plans, isEmpty);

    await finish(tester);
  });

  // 재탐색을 기다리는 동안 구간이 넘어가면 그 결과는 남의 구간 것이다.
  testWidgets('GuideSession on a walk leg when the leg changes while the '
      'replan is pending discards the result', (tester) async {
    final session = await answerAfterLegChange(tester);

    expect(session.tracker.index, 1);
    expect(session.tracker.current.toName, '도착지');
    expect(session.tracker.legs.first.polyline, _planned);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg after a discarded replan replans on '
      'a deviation from the next leg', (tester) async {
    await answerAfterLegChange(tester);
    clock = _base.add(const Duration(minutes: 1));
    await push(tester, _offSecondLeg(), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg after an empty replan result '
      'replans on a deviation a minute later', (tester) async {
    final session = await start(tester, _oneWalk());
    await push(tester, _offFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    api.reply = _detour('도착지');
    clock = _base.add(const Duration(minutes: 1));
    await push(tester, _offFirstLeg(), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);
    expect(session.tracker.current.polyline, _fresh);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg after the replan call throws '
      'replans on a deviation a minute later', (tester) async {
    api.fail = true;
    final session = await start(tester, _oneWalk());
    await push(tester, _offFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    api.fail = false;
    api.reply = _detour('도착지');
    clock = _base.add(const Duration(minutes: 1));
    await push(tester, _offFirstLeg(), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);
    expect(session.tracker.current.polyline, _fresh);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg 59 seconds after a replan does not '
      'replan again', (tester) async {
    api.reply = _detour('도착지');
    await start(tester, _oneWalk());
    await push(tester, _offFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    clock = _base.add(const Duration(seconds: 59));
    await push(tester, _pos(37.501, 127.0), count: 5); // 다시 찾은 경로에서도 벗어난다
    await tester.pumpAndSettle();

    expect(api.plans.length, 1);

    await finish(tester);
  });

  // 1분 제한에 걸려 버린 신호가 셈을 소비한 채로 남으면 안 된다.
  testWidgets('GuideSession on a walk leg after a rate-limited deviation '
      'replans on a deviation a minute after the last replan', (tester) async {
    api.reply = _detour('도착지');
    await start(tester, _oneWalk());
    await push(tester, _offFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    await push(tester, _pos(37.501, 127.0), count: 5);
    await tester.pumpAndSettle();
    clock = _base.add(const Duration(minutes: 1));
    await push(tester, _pos(37.501, 127.0), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg after the leg advances by position '
      'restarts the off-route count', (tester) async {
    final session = await start(tester, _twoWalks());
    await push(tester, _offFirstLeg(), count: 4);
    await push(tester, _pos(37.502, 127.0)); // 첫 구간 끝 → 자동 인계
    await push(tester, _offSecondLeg(), count: 4);
    await tester.pumpAndSettle();

    expect(session.tracker.index, 1);
    expect(api.plans, isEmpty);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg after going back a leg restarts the '
      'off-route count', (tester) async {
    final session = await start(tester, _twoWalks());
    session.nextLeg();
    await _settle(tester);
    await push(tester, _offSecondLeg(), count: 4);
    session.prevLeg();
    await _settle(tester);
    await push(tester, _offFirstLeg(), count: 4);
    await tester.pumpAndSettle();

    expect(session.tracker.index, 0);
    expect(api.plans, isEmpty);

    await finish(tester);
  });
}
