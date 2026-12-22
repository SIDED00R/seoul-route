import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_screen.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/route/itinerary.dart';
import 'package:seoul_route/route/plan_request.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../support/guide_harness.dart';
import '../support/polyline_encode.dart';

final _base = DateTime.now();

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

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: Place(
    name: '도착지',
    address: '',
    latitude: 37.502,
    longitude: 127.0,
  ),
);

late FakeGeolocator geolocator;
late ReplanApi api;
late DateTime clock;

String _formatMinuteText(int minutes) =>
    _base.add(Duration(minutes: minutes)).toIso8601String();

Leg _makeLeg(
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
  start: _formatMinuteText(0),
  end: _formatMinuteText(5),
);

Itinerary _makeItinerary(List<Leg> legs) => Itinerary(
  start: _formatMinuteText(0),
  end: _formatMinuteText(10),
  durationSeconds: 600,
  transfers: 0,
  walkDistanceMeters: 444,
  legs: legs,
);

/// 도보 한 구간(37.5 → 37.502).
Itinerary _makeOneWalk() => _makeItinerary([_makeLeg(_planned, name: '도착지')]);

/// 도보 두 구간. 첫 구간 끝(37.502,127.0)에 닿으면 자동으로 둘째로 넘어간다.
Itinerary _makeTwoWalks() => _makeItinerary([
  _makeLeg(_planned, name: '중간'),
  _makeLeg(
    encodePolyline([const LatLng(37.502, 127.0), const LatLng(37.504, 127.0)]),
    name: '도착지',
    fromLatitude: 37.502,
    toLatitude: 37.504,
  ),
]);

/// 동쪽으로 도는 한 구간짜리 다시 찾기 응답.
PlanResult _makeDetour(String name) => PlanResult(
  itineraries: [
    _makeItinerary([_makeLeg(_fresh, name: name)]),
  ],
);

// 첫 구간 경로선에서 동쪽으로 약 176m 떨어진 자리. 연속 5회면 이탈로 본다.
Position _makePositionOffFirstLeg() => makePosition(37.501, 127.002);

// 둘째 구간 경로선에서 동쪽으로 약 176m 떨어진 자리.
Position _makePositionOffSecondLeg() => makePosition(37.503, 127.002);

void main() {
  const channel = MethodChannel('seoul_route/notification_permission');

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async => true);
    geolocator = FakeGeolocator();
    GeolocatorPlatform.instance = geolocator;
    api = ReplanApi();
    clock = _base;
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
  });

  _registerWalkReplanTests();
  _registerBikeLegTests();
  _registerDiscardedReplanTests();
  _registerEmptyOrFailedReplanTests();
  _registerRateLimitTests();
  _registerLegAdvanceTests();
}

/// count 번 같은 자리 표본을 넣는다.
Future<void> push(
  WidgetTester tester,
  Position position, {
  int count = 1,
}) async {
  for (var i = 0; i < count; i++) {
    geolocator.controller.add(position);
    await settle(tester);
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
  await settle(tester);
  await push(tester, makePosition(37.5, 127.0));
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
  final session = await start(tester, _makeTwoWalks());
  await push(tester, _makePositionOffFirstLeg(), count: 5);
  session.goToNextLeg();
  await settle(tester);
  hold.complete(_makeDetour('중간'));
  await tester.pumpAndSettle();
  api.held = null;
  return session;
}

void _registerWalkReplanTests() {
  testWidgets('GuideSession on a walk leg after 5 samples off the route '
      'replans on foot to the leg end and swaps the leg', (tester) async {
    api.reply = _makeDetour('도착지');
    final session = await start(tester, _makeOneWalk());
    await push(tester, _makePositionOffFirstLeg(), count: 5);
    await tester.pumpAndSettle();

    final sent = api.plans.single;
    expect(sent.origin.latitude, 37.501);
    expect(sent.origin.longitude, 127.002);
    expect(sent.destination.name, '도착지');
    expect(sent.destination.latitude, 37.502);
    expect(sent.destination.longitude, 127.0);
    expect(sent.segmentModes, [SegmentMode.walk]);
    expect(session.tracker.current.polyline, _fresh);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg with 51 m accuracy samples off the '
      'route does not replan', (tester) async {
    await start(tester, _makeOneWalk());
    await push(tester, makePosition(37.501, 127.002, accuracy: 51), count: 8);
    await tester.pumpAndSettle();

    expect(api.plans, isEmpty);

    await finish(tester);
  });
}

void _registerBikeLegTests() {
  testWidgets('GuideSession on a bike leg off the route does not replan', (
    tester,
  ) async {
    await start(
      tester,
      _makeItinerary([_makeLeg(_planned, name: '도착지', mode: 'BICYCLE')]),
    );
    await push(tester, _makePositionOffFirstLeg(), count: 8);
    await tester.pumpAndSettle();

    expect(api.plans, isEmpty);

    await finish(tester);
  });
}

void _registerDiscardedReplanTests() {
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
    await push(tester, _makePositionOffSecondLeg(), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);

    await finish(tester);
  });
}

void _registerEmptyOrFailedReplanTests() {
  testWidgets('GuideSession on a walk leg after an empty replan result '
      'replans on a deviation a minute later', (tester) async {
    final session = await start(tester, _makeOneWalk());
    await push(tester, _makePositionOffFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    api.reply = _makeDetour('도착지');
    clock = _base.add(const Duration(minutes: 1));
    await push(tester, _makePositionOffFirstLeg(), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);
    expect(session.tracker.current.polyline, _fresh);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg after the replan call throws '
      'replans on a deviation a minute later', (tester) async {
    api.fail = true;
    final session = await start(tester, _makeOneWalk());
    await push(tester, _makePositionOffFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    api.fail = false;
    api.reply = _makeDetour('도착지');
    clock = _base.add(const Duration(minutes: 1));
    await push(tester, _makePositionOffFirstLeg(), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);
    expect(session.tracker.current.polyline, _fresh);

    await finish(tester);
  });
}

void _registerRateLimitTests() {
  testWidgets('GuideSession on a walk leg 59 seconds after a replan does not '
      'replan again', (tester) async {
    api.reply = _makeDetour('도착지');
    await start(tester, _makeOneWalk());
    await push(tester, _makePositionOffFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    clock = _base.add(const Duration(seconds: 59));
    await push(
      tester,
      makePosition(37.501, 127.0),
      count: 5,
    ); // 다시 찾은 경로에서도 벗어난다
    await tester.pumpAndSettle();

    expect(api.plans.length, 1);

    await finish(tester);
  });

  // 1분 제한에 걸려 버린 신호가 셈을 소비한 채로 남으면 안 된다.
  testWidgets('GuideSession on a walk leg after a rate-limited deviation '
      'replans on a deviation a minute after the last replan', (tester) async {
    api.reply = _makeDetour('도착지');
    await start(tester, _makeOneWalk());
    await push(tester, _makePositionOffFirstLeg(), count: 5);
    await tester.pumpAndSettle();
    await push(tester, makePosition(37.501, 127.0), count: 5);
    await tester.pumpAndSettle();
    clock = _base.add(const Duration(minutes: 1));
    await push(tester, makePosition(37.501, 127.0), count: 5);
    await tester.pumpAndSettle();

    expect(api.plans.length, 2);

    await finish(tester);
  });
}

void _registerLegAdvanceTests() {
  testWidgets('GuideSession on a walk leg after the leg advances by position '
      'restarts the off-route count', (tester) async {
    final session = await start(tester, _makeTwoWalks());
    await push(tester, _makePositionOffFirstLeg(), count: 4);
    await push(tester, makePosition(37.502, 127.0)); // 첫 구간 끝 → 자동 인계
    await push(tester, _makePositionOffSecondLeg(), count: 4);
    await tester.pumpAndSettle();

    expect(session.tracker.index, 1);
    expect(api.plans, isEmpty);

    await finish(tester);
  });

  testWidgets('GuideSession on a walk leg after going back a leg restarts the '
      'off-route count', (tester) async {
    final session = await start(tester, _makeTwoWalks());
    session.goToNextLeg();
    await settle(tester);
    await push(tester, _makePositionOffSecondLeg(), count: 4);
    session.goToPreviousLeg();
    await settle(tester);
    await push(tester, _makePositionOffFirstLeg(), count: 4);
    await tester.pumpAndSettle();

    expect(session.tracker.index, 0);
    expect(api.plans, isEmpty);

    await finish(tester);
  });
}
