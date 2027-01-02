import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/guide_store.dart';
import 'package:seoul_route/guide/instruction/next_arrival.dart';
import 'package:seoul_route/guide/trace/trace_sample.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/plan/plan_request.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'guide_harness.dart';

final oneLeg = [makeLegJson(to: '도착지', toLatitude: 37.502)];
final twoLegs = [
  makeLegJson(to: '중간', toLatitude: 37.501),
  {...makeLegJson(to: '도착지', toLatitude: 37.502), 'from_latitude': 37.501},
];

// 지하철(37.5 → 37.501) 뒤에 도착지까지 걷는다.
final subwayThenWalk = [
  makeSubwayJson(37.501),
  {...makeLegJson(to: '도착지', toLatitude: 37.502), 'from_latitude': 37.501},
];

const guideRequest = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: Place(
    name: '도착지',
    address: '',
    latitude: 37.502,
    longitude: 127.0,
  ),
);

const store = GuideStore();
const _statusChannel = MethodChannel('seoul_route/guide_status');
const _permissionChannel = MethodChannel('seoul_route/notification_permission');
late FakeGeolocator geolocator;
late LifecycleApi api;

class LifecycleApi extends ApiClient {
  LifecycleApi() : super(baseUrl: 'http://x', token: 't');

  int startCalls = 0;
  final List<String> ended = [];

  /// 이동 기록 요청이 서버에 닿지 않는다.
  bool isOffline = false;
  bool endFails = false;
  int planCalls = 0;
  final List<TraceSample> uploaded = [];

  /// 표본을 받는 순간에 trip 을 주고 부른다. 던지면 그 요청이 실패한다.
  void Function(String tripId)? onUpload;

  /// 종료 요청을 받는 순간에 부른다.
  void Function()? onEnd;

  /// 있으면 종료 응답을 이것이 끝날 때까지 붙잡아 둔다.
  Completer<void>? endGate;

  /// 있으면 재탐색 응답으로 이것의 결과를 준다(없으면 실패).
  Completer<PlanResult>? planGate;

  @override
  Future<String> startTrip() async {
    _checkConnection();
    startCalls++;
    return 'T$startCalls';
  }

  @override
  Future<void> uploadTraces(String tripId, List samples) async {
    _checkConnection();
    onUpload?.call(tripId);
    uploaded.addAll(samples.cast<TraceSample>());
  }

  void _checkConnection() {
    if (isOffline) throw const SocketException('연결 없음');
  }

  @override
  Future<Map<String, dynamic>> endTrip(String tripId) async {
    _checkConnection();
    ended.add(tripId);
    onEnd?.call();
    await endGate?.future;
    if (endFails) throw ApiException(503, '서버 없음');
    return const {'samples': 3};
  }

  /// 어느 구간을 물어도 답하는 다음 차들의 도착 시각.
  List<DateTime> liveArrivals = const [];

  @override
  Future<({List<NextArrival> arrivals, bool ended})> fetchNextArrivals(
    Leg leg,
    DateTime Function() readClock,
  ) async => (
    arrivals: [for (final time in liveArrivals) NextArrival(arrivesAt: time)],
    ended: false,
  );

  @override
  Future<PlanResult> plan(PlanRequest request) async {
    planCalls++;
    final gate = planGate;
    if (gate != null) return gate.future;
    throw ApiException(503, '서버 없음');
  }
}

// 도착지는 (37.502, 127.0). 0.001도 ≈ 111m 라 37.50195 는 약 6m 안이다.
Map<String, dynamic> makeLegJson({
  required String to,
  required double toLatitude,
}) => {
  'mode': 'WALK',
  'duration_seconds': 300,
  'distance_meters': 222,
  'from_name': '출발',
  'to_name': to,
  'from_latitude': 37.5,
  'from_longitude': 127.0,
  'to_latitude': toLatitude,
  'to_longitude': 127.0,
  'start': '2026-09-20T09:00:00+09:00',
  'end': '2026-09-20T09:05:00+09:00',
};

Map<String, dynamic> makeSubwayJson(double toLatitude) => {
  ...makeLegJson(to: '역', toLatitude: toLatitude),
  'mode': 'SUBWAY',
  'transit_leg': true,
  'route': '2호선',
};

Map<String, dynamic> makeItineraryJson(List<Map<String, dynamic>> legs) => {
  'start': '2026-09-20T09:00:00+09:00',
  'end': '2026-09-20T09:05:00+09:00',
  'duration_seconds': 300,
  'transfers': 0,
  'walk_distance_meters': 222,
  'legs': legs,
};

// 도착지에서 약 6m.
Position makePositionAtDestination() => makePosition(37.50195, 127.0);

// 도착지 옆이지만 경로선에서 약 130m 떨어진 자리. 다섯 번이면 도보 이탈 재탐색을 요청한다.
Position makePositionOffRoute() => makePosition(37.50195, 127.0015);

/// 테스트마다 안내·저장소·채널·위치 제공자·서버 대역을 새로 깐다. main 첫머리에서 한 번 부른다.
void useGuideFixture() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(_statusChannel, (_) async => null);
    messenger.setMockMethodCallHandler(_permissionChannel, (_) async => true);
    geolocator = FakeGeolocator();
    GeolocatorPlatform.instance = geolocator;
    api = LifecycleApi();
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(_statusChannel, null);
    messenger.setMockMethodCallHandler(_permissionChannel, null);
  });
}

GuideSession _createSession(
  List<Map<String, dynamic>> legs,
  DateTime Function()? clock,
) {
  final session = GuideSession(
    api: api,
    request: guideRequest,
    itinerary: Itinerary.fromJson(makeItineraryJson(legs)),
    speak: (_) async {},
    store: store,
    clock: clock,
  );
  ActiveGuide.instance.set(session);
  return session;
}

Future<GuideSession> startSession(
  List<Map<String, dynamic>> legs, {
  DateTime Function()? clock,
}) async {
  final session = _createSession(legs, clock);
  await session.start();
  await pumpEventQueue();
  return session;
}

Future<void> push(Position position, {int count = 1}) async {
  for (var i = 0; i < count; i++) {
    geolocator.controller.add(position);
    await pumpEventQueue();
  }
}

/// 09:04:00 부터 5초 간격 시각을 단 도착지 표본을 count 개 넣는다.
Future<void> pushStampedAtDestination(int count) async {
  for (var i = 0; i < count; i++) {
    final stamp = DateTime(2026, 9, 20, 9, 4, 5 * i);
    await push(makePosition(37.50195, 127.0, timestamp: stamp));
  }
}

/// 프로세스가 죽은 셈: 세션만 버리고 디스크 값은 그대로 둔다.
void killProcess() => ActiveGuide.instance.session.value = null;

// 10초 점검은 세션을 만든 영역의 타이머라 testWidgets 의 가짜 시계로 흘린다.
Future<GuideSession> startTicking(
  WidgetTester tester,
  List<Map<String, dynamic>> legs,
  DateTime Function() clock,
) async {
  final session = _createSession(legs, clock);
  unawaited(session.start());
  await settle(tester);
  return session;
}

Future<void> arrive(WidgetTester tester) async {
  for (var i = 0; i < 3; i++) {
    geolocator.controller.add(makePositionAtDestination());
    await settle(tester);
  }
}

// 스트림 구독 해제(cancel)의 Future 는 루트 zone 이라 가짜 시계 pump 로는 흐르지 않는다 — runAsync 로 한 번 흘린다.
Future<void> tick(WidgetTester tester) async {
  await tester.pump(GuideSession.tickInterval);
  await settle(tester);
  await tester.runAsync(() => Future<void>.delayed(Duration.zero));
  await settle(tester);
}

/// 세션의 10초 점검 타이머를 끈다.
Future<void> stopTicking(WidgetTester tester) async {
  ActiveGuide.instance.clear();
  await tester.pump(GuideSession.tickInterval);
}
