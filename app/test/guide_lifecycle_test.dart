import 'dart:async';
import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:seoul_route/api/client.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_restore.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/guide_store.dart';
import 'package:seoul_route/models/itinerary.dart';
import 'package:seoul_route/models/place.dart';
import 'package:seoul_route/models/plan_request.dart';
import 'package:seoul_route/models/trace_sample.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _Geo extends GeolocatorPlatform {
  final controller = StreamController<Position>.broadcast();
  LocationPermission permission = LocationPermission.whileInUse;
  bool serviceEnabled = true;

  /// 권한을 확인하는 동안(플랫폼 왕복) 할 일. 복원 중 새 안내가 끼어드는 상황을 흉내 낸다.
  void Function()? onCheckPermission;

  @override
  Future<LocationPermission> checkPermission() async {
    onCheckPermission?.call();
    return permission;
  }

  @override
  Future<bool> isLocationServiceEnabled() async => serviceEnabled;

  @override
  Stream<Position> getPositionStream({LocationSettings? locationSettings}) =>
      controller.stream;
}

class _Api extends ApiClient {
  _Api() : super(baseUrl: 'http://x', token: 't');

  int startCalls = 0;
  final List<String> ended = [];
  bool endFails = false;
  int planCalls = 0;
  final List<TraceSample> uploaded = [];

  /// 종료 요청을 받는 순간에 부른다.
  void Function()? onEnd;

  /// 있으면 종료 응답을 이것이 끝날 때까지 붙잡아 둔다.
  Completer<void>? endGate;

  /// 있으면 재탐색 응답으로 이것의 결과를 준다(없으면 실패).
  Completer<PlanResult>? planGate;

  @override
  Future<String> startTrip() async {
    startCalls++;
    return 'T$startCalls';
  }

  @override
  Future<void> uploadTraces(String tripId, List samples) async =>
      uploaded.addAll(samples.cast<TraceSample>());

  @override
  Future<Map<String, dynamic>> endTrip(String tripId) async {
    ended.add(tripId);
    onEnd?.call();
    await endGate?.future;
    if (endFails) throw ApiException(503, '서버 없음');
    return const {'samples': 3};
  }

  @override
  Future<PlanResult> plan(PlanRequest req) async {
    planCalls++;
    final gate = planGate;
    if (gate != null) return gate.future;
    throw ApiException(503, '서버 없음');
  }
}

Position _pos(double lat, double lon, {double acc = 8, DateTime? ts}) =>
    Position(
      latitude: lat,
      longitude: lon,
      timestamp: ts ?? DateTime.now(),
      accuracy: acc,
      altitude: 0,
      altitudeAccuracy: 0,
      heading: 0,
      headingAccuracy: 0,
      speed: 0,
      speedAccuracy: 0,
    );

// 도착지는 (37.502, 127.0). 0.001도 ≈ 111m 라 37.50195 는 약 6m 안이다.
Map<String, dynamic> _legJson({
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

Map<String, dynamic> _subwayJson(double toLatitude) => {
  ..._legJson(to: '역', toLatitude: toLatitude),
  'mode': 'SUBWAY',
  'transit_leg': true,
  'route': '2호선',
};

Map<String, dynamic> _itineraryJson(List<Map<String, dynamic>> legs) => {
  'start': '2026-09-20T09:00:00+09:00',
  'end': '2026-09-20T09:05:00+09:00',
  'duration_seconds': 300,
  'transfers': 0,
  'walk_distance_meters': 222,
  'legs': legs,
};

final _oneLeg = [_legJson(to: '도착지', toLatitude: 37.502)];
final _twoLegs = [
  _legJson(to: '중간', toLatitude: 37.501),
  {..._legJson(to: '도착지', toLatitude: 37.502), 'from_latitude': 37.501},
];

// 지하철(37.5 → 37.501) 뒤에 도착지까지 걷는다.
final _subwayThenWalk = [
  _subwayJson(37.501),
  {..._legJson(to: '도착지', toLatitude: 37.502), 'from_latitude': 37.501},
];

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', lat: 37.5, lon: 127.0),
  destination: Place(name: '도착지', address: '', lat: 37.502, lon: 127.0),
);

// 도착지에서 약 6m.
Position _atDestination() => _pos(37.50195, 127.0);

// 도착지 옆이지만 경로선에서 약 130m 떨어진 자리. 다섯 번이면 도보 이탈 재탐색을 요청한다.
Position _offRoute() => _pos(37.50195, 127.0015);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const store = GuideStore();
  const statusChannel = MethodChannel('seoul_route/guide_status');
  const permChannel = MethodChannel('seoul_route/notification_permission');
  late _Geo geo;
  late _Api api;

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(statusChannel, (_) async => null);
    messenger.setMockMethodCallHandler(permChannel, (_) async => true);
    geo = _Geo();
    GeolocatorPlatform.instance = geo;
    api = _Api();
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(statusChannel, null);
    messenger.setMockMethodCallHandler(permChannel, null);
  });

  Future<GuideSession> startSession(
    List<Map<String, dynamic>> legs, {
    DateTime Function()? clock,
  }) async {
    final s = GuideSession(
      api: api,
      request: _request,
      itinerary: Itinerary.fromJson(_itineraryJson(legs)),
      speak: (_) async {},
      store: store,
      clock: clock,
    );
    ActiveGuide.instance.set(s);
    await s.start();
    await pumpEventQueue();
    return s;
  }

  Future<void> push(Position p, {int count = 1}) async {
    for (var i = 0; i < count; i++) {
      geo.controller.add(p);
      await pumpEventQueue();
    }
  }

  /// 09:04:00 부터 5초 간격 시각을 단 도착지 표본을 count 개 넣는다.
  Future<void> pushStampedAtDestination(int count) async {
    for (var i = 0; i < count; i++) {
      await push(_pos(37.50195, 127.0, ts: DateTime(2026, 9, 20, 9, 4, 5 * i)));
    }
  }

  /// 프로세스가 죽은 셈: 세션만 버리고 디스크 값은 그대로 둔다.
  void killProcess() => ActiveGuide.instance.session.value = null;

  test('GuideSession on the last leg after 3 samples within the arrival '
      'radius ends the trip by itself', () async {
    final s = await startSession(_oneLeg);
    await push(_atDestination(), count: 3);

    expect(api.ended, ['T1']);
    expect(s.ended, isTrue);
  });

  // 회귀(이슈 #127): 위치 스트림은 포그라운드 서비스라, 종료 요청보다 먼저 끊으면 백그라운드 앱은 네트워크를 잃어
  // 요청이 나가지 못했다.
  test('GuideSession ending the trip keeps the position stream until the end '
      'request succeeds', () async {
    final listeningAtRequest = <bool>[];
    api.onEnd = () => listeningAtRequest.add(geo.controller.hasListener);
    await startSession(_oneLeg);
    await push(_atDestination(), count: 3);

    expect(listeningAtRequest, [true]);
    expect(geo.controller.hasListener, isFalse);
  });

  // 다시 보내는 것은 10초 점검이 맡는다.
  test('GuideSession after a failed automatic end keeps the position stream '
      'and does not send the end request again on later samples', () async {
    api.endFails = true;
    final s = await startSession(_oneLeg);
    await push(_atDestination(), count: 8);

    expect(api.ended, ['T1']);
    expect(s.ended, isFalse);
    expect(geo.controller.hasListener, isTrue);
  });

  test('GuideSession after moving legs by hand restarts the arrival '
      'count', () async {
    final s = await startSession(_twoLegs);
    await push(_pos(37.50095, 127.0)); // 마지막 구간으로
    await push(_atDestination(), count: 2);
    s.prevLeg();
    s.nextLeg();
    await push(_atDestination(), count: 2);

    expect(api.ended, isEmpty);
  });

  test('GuideSession after arriving with the end request failing does not '
      'replan off the route', () async {
    api.endFails = true;
    api.planGate = Completer<PlanResult>();
    await startSession(_oneLeg);
    await push(_atDestination(), count: 3);
    await push(_offRoute(), count: 6);

    expect(api.planCalls, 0);
  });

  // 갈아 끼우면 도착 상태가 지워져 종료를 다시 보내지 않는다.
  test('GuideSession arriving while a replan is pending discards the late '
      'replan result', () async {
    api.planGate = Completer<PlanResult>();
    api.endFails = true;
    final s = await startSession(_oneLeg);
    await push(_offRoute(), count: 5);
    await push(_atDestination(), count: 3);
    api.planGate!.complete(
      PlanResult(
        itineraries: [
          Itinerary.fromJson(
            _itineraryJson([_legJson(to: '다시 찾은 길', toLatitude: 37.502)]),
          ),
        ],
      ),
    );
    await pumpEventQueue();

    expect(api.planCalls, 1);
    expect(api.ended, ['T1']);
    expect(s.tracker.current.toName, '도착지');
  });

  test('GuideSession after arriving with the end request failing does not '
      'upload samples received after the arrival', () async {
    api.endFails = true;
    final s = await startSession(_oneLeg);
    await pushStampedAtDestination(5); // 셋째가 도착 확정
    api.endFails = false;
    await s.end();

    expect(api.uploaded.map((e) => e.timestamp), [
      DateTime(2026, 9, 20, 9, 4, 0),
      DateTime(2026, 9, 20, 9, 4, 5),
      DateTime(2026, 9, 20, 9, 4, 10),
    ]);
  });

  test('GuideSession replaced while its end request is pending does not '
      'remove the next guide when the response arrives', () async {
    api.endGate = Completer<void>();
    final old = await startSession(_oneLeg);
    final ending = old.end();
    await pumpEventQueue();
    final fresh = await startSession(_oneLeg); // 앞 안내를 놓는다(dispose)
    api.endGate!.complete();
    await ending;
    await pumpEventQueue();

    expect((await store.load())?.tripId, 'T2');
    expect(fresh.ended, isFalse);
  });

  // 10초 점검은 세션을 만든 영역의 타이머라 testWidgets 의 가짜 시계로 흘린다.
  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 10; i++) {
      await tester.pump();
    }
  }

  Future<GuideSession> startTicking(
    WidgetTester tester,
    List<Map<String, dynamic>> legs,
    DateTime Function() clock,
  ) async {
    final s = GuideSession(
      api: api,
      request: _request,
      itinerary: Itinerary.fromJson(_itineraryJson(legs)),
      speak: (_) async {},
      store: store,
      clock: clock,
    );
    ActiveGuide.instance.set(s);
    unawaited(s.start());
    await settle(tester);
    return s;
  }

  Future<void> arrive(WidgetTester tester) async {
    for (var i = 0; i < 3; i++) {
      geo.controller.add(_atDestination());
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

  testWidgets('GuideSession after a failed automatic end sends the end '
      'request again on the next 10 second tick', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final s = await startTicking(tester, _oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 5, 10);
    await tick(tester);

    expect(api.ended, ['T1', 'T1']);
    expect(s.ended, isFalse);

    await stopTicking(tester);
  });

  testWidgets('GuideSession after a failed automatic end ends on the tick '
      'whose retry succeeds and stops retrying', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final s = await startTicking(tester, _oneLeg, () => now);
    await arrive(tester);
    api.endFails = false;
    now = DateTime(2026, 9, 20, 9, 5, 10);
    await tick(tester);
    now = DateTime(2026, 9, 20, 9, 5, 20);
    await tick(tester);

    expect(api.ended, ['T1', 'T1']);
    expect(s.ended, isTrue);
    expect(geo.controller.hasListener, isFalse);

    await stopTicking(tester);
  });

  testWidgets('GuideSession 1 second before the arrival retry deadline keeps '
      'the position stream', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    await startTicking(tester, _oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 9, 59);
    await tick(tester);

    expect(geo.controller.hasListener, isTrue);

    await stopTicking(tester);
  });

  testWidgets('GuideSession at the arrival retry deadline stops the position '
      'stream and stops retrying without ending', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final s = await startTicking(tester, _oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 10);
    await tick(tester);
    now = DateTime(2026, 9, 20, 9, 10, 10);
    await tick(tester);

    expect(geo.controller.hasListener, isFalse);
    expect(api.ended, ['T1', 'T1']);
    expect(s.ended, isFalse);

    await stopTicking(tester);
  });

  testWidgets('GuideSession end after the arrival retry deadline ends the '
      'trip', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final s = await startTicking(tester, _oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 10);
    await tick(tester);
    api.endFails = false;
    await tester.runAsync(s.end);

    expect(s.ended, isTrue);

    await stopTicking(tester);
  });

  testWidgets('GuideSession prevLeg after arriving stops retrying the end '
      'request', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final s = await startTicking(tester, _twoLegs, () => now);
    geo.controller.add(_pos(37.50095, 127.0)); // 마지막 구간으로
    await settle(tester);
    await arrive(tester);
    s.prevLeg();
    now = DateTime(2026, 9, 20, 9, 5, 10);
    await tick(tester);

    expect(api.ended, ['T1']);
    expect(s.tracker.index, 0);

    await stopTicking(tester);
  });

  testWidgets('GuideSession on a subway leg with no position samples '
      'advances the leg when the clock passes its planned end', (tester) async {
    var now = DateTime.parse('2026-09-20T09:00:00+09:00');
    final s = await startTicking(tester, _subwayThenWalk, () => now);
    now = DateTime.parse('2026-09-20T09:05:05+09:00');
    await tick(tester);

    expect(s.tracker.index, 1);

    await stopTicking(tester);
  });

  // 화면이 정확도를 넘기지 않으면 지하에서 튄 위치가 도보 안내 단계를 넘긴다.
  test('GuideSession on a walk leg with a 100 m accuracy sample at the next '
      'corner does not advance the walk step', () async {
    final s = await startSession([
      {
        ..._legJson(to: '도착지', toLatitude: 37.5215),
        'from_latitude': 37.52,
        'steps': [
          {
            'direction': 'DEPART',
            'distance_meters': 100,
            'latitude': 37.52,
            'longitude': 127.0,
          },
          {
            'direction': 'LEFT',
            'distance_meters': 60,
            'latitude': 37.5209,
            'longitude': 127.0,
          },
          {
            'direction': 'RIGHT',
            'distance_meters': 60,
            'latitude': 37.5209,
            'longitude': 127.0007,
          },
        ],
      },
    ]);
    await push(_pos(37.5209, 127.0, acc: 100)); // 첫 모퉁이(LEFT) 위

    expect(s.instr.cueKey, 'L0:T1');
  });

  test('GuideSession start saves the guide with its trip and leg', () async {
    await startSession(_twoLegs);

    final saved = await store.load();
    expect(saved?.tripId, 'T1');
    expect(saved?.legIndex, 0);
  });

  test('GuideSession on a leg advance saves the new leg index', () async {
    await startSession(_twoLegs);
    await push(_pos(37.50095, 127.0));

    expect((await store.load())?.legIndex, 1);
  });

  test('GuideSession end removes the saved guide', () async {
    final s = await startSession(_twoLegs);
    await s.end();

    expect(await store.load(), isNull);
  });

  test('GuideSession dispose removes the saved guide', () async {
    final s = await startSession(_twoLegs);
    s.dispose();
    killProcess();
    await pumpEventQueue();

    expect(await store.load(), isNull);
  });

  // trip 을 새로 내면 앞 trip 이 열린 채 남는다.
  test('restoreGuide with a saved guide resumes at the saved leg without '
      'starting a new trip', () async {
    await startSession(_twoLegs);
    await push(_pos(37.50095, 127.0)); // 둘째 구간으로
    final saved = await store.load();
    killProcess();
    final resumed = await restoreGuide(api, store: store);

    final s = ActiveGuide.instance.current!;
    expect(resumed, isTrue);
    expect(api.startCalls, 1);
    expect(s.tracker.index, 1);
    expect(s.tracker.legs.length, 2);
    expect(s.startedAt, saved!.startedAt);
  });

  test('GuideSession end on a guide resumed by restoreGuide closes the saved '
      'trip', () async {
    await startSession(_twoLegs);
    killProcess();
    await restoreGuide(api, store: store);
    await ActiveGuide.instance.current!.end();

    expect(api.ended, ['T1']);
  });

  // 권한이 갖춰진 다음 실행에서 되살아나야 한다.
  test('restoreGuide without the location permission does not resume and '
      'keeps the saved guide', () async {
    await startSession(_twoLegs);
    killProcess();
    geo.permission = LocationPermission.denied;
    final resumed = await restoreGuide(api, store: store);

    expect(resumed, isFalse);
    expect(ActiveGuide.instance.current, isNull);
    expect((await store.load())?.tripId, 'T1');
  });

  test('restoreGuide with device location off does not resume and keeps the '
      'saved guide', () async {
    await startSession(_twoLegs);
    killProcess();
    geo.serviceEnabled = false;
    final resumed = await restoreGuide(api, store: store);

    expect(resumed, isFalse);
    expect(ActiveGuide.instance.current, isNull);
    expect((await store.load())?.tripId, 'T1');
  });

  test('restoreGuide when another guide starts during the permission check '
      'keeps that guide', () async {
    await startSession(_twoLegs);
    killProcess();
    final other = GuideSession(
      api: api,
      request: _request,
      itinerary: Itinerary.fromJson(_itineraryJson(_oneLeg)),
      speak: (_) async {},
      store: store,
    );
    geo.onCheckPermission = () => ActiveGuide.instance.session.value = other;
    final resumed = await restoreGuide(api, store: store);

    expect(resumed, isFalse);
    expect(ActiveGuide.instance.current, same(other));
  });

  group('경유지 체류(이슈 #130)', () {
    // 09:00~09:05 경유지(코엑스, 37.501)까지 도보 → 체류 30분 → 09:35~09:40 도착지(37.502)까지 도보.
    DateTime at(int m) => DateTime(2026, 9, 20, 9, m);
    Map<String, dynamic> walk(
      String to,
      double fromLatitude,
      double toLatitude,
      int from,
      int until, {
      bool stay = false,
    }) => {
      'mode': 'WALK',
      'duration_seconds': (until - from) * 60,
      'distance_meters': 111,
      'from_name': 'x',
      'to_name': to,
      'from_latitude': fromLatitude,
      'from_longitude': 127.0,
      'to_latitude': toLatitude,
      'to_longitude': 127.0,
      'start': at(from).toIso8601String(),
      'end': at(until).toIso8601String(),
      if (stay) 'stay_via': 1,
      if (stay) 'stay_seconds': 1800,
    };
    Itinerary viaItinerary(List<Map<String, dynamic>> legs, int endMinutes) =>
        Itinerary.fromJson({
          'start': at(0).toIso8601String(),
          'end': at(endMinutes).toIso8601String(),
          'duration_seconds': endMinutes * 60,
          'transfers': 0,
          'walk_distance_meters': 222,
          'legs': legs,
        });
    final itinerary = viaItinerary([
      walk('코엑스', 37.5, 37.501, 0, 5, stay: true),
      walk('도착지', 37.501, 37.502, 35, 40),
    ], 40);
    const viaRequest = PlanRequest(
      origin: Place(name: '출발', address: '', lat: 37.5, lon: 127.0),
      destination: Place(name: '도착지', address: '', lat: 37.502, lon: 127.0),
      via: [Place(name: '코엑스', address: '', lat: 37.501, lon: 127.0)],
      viaStayMinutes: [30],
    );
    late DateTime clock;

    Future<GuideSession> startAt(int minute, {Itinerary? route}) async {
      clock = at(minute);
      final s = GuideSession(
        api: api,
        request: viaRequest,
        itinerary: route ?? itinerary,
        speak: (_) async {},
        store: store,
        clock: () => clock,
      );
      ActiveGuide.instance.set(s);
      await s.start();
      return s;
    }

    /// 계획(09:05)보다 5분 늦은 09:10 에 경유지에 닿는다.
    Future<GuideSession> stayAtVia({Itinerary? route}) async {
      final s = await startAt(10, route: route);
      await push(_pos(37.501, 127.0));
      return s;
    }

    /// 09:11 부터 1분마다 도보 경로선에서 약 170m 떨어진(도착지 반경 밖) 자리 표본을 여섯 개 넣는다.
    Future<void> lookAround() async {
      for (var i = 0; i < 6; i++) {
        clock = at(11 + i);
        await push(_pos(37.5035, 127.0));
      }
    }

    test('GuideSession on reaching a stay via starts the stay and shifts the '
        'arrival by the delay', () async {
      final s = await stayAtVia();

      expect(s.staying, isTrue);
      expect(s.tracker.index, 1);
      expect(s.stayUntil, DateTime(2026, 9, 20, 9, 40));
      // 계획 09:40 도착 + 경유지를 5분 늦게 떠남
      expect(s.eta, DateTime(2026, 9, 20, 9, 45));
    });

    test('GuideSession while staying off the walking route does not '
        'replan', () async {
      final s = await stayAtVia();
      await lookAround();

      expect(api.planCalls, 0);
      expect(s.staying, isTrue);
    });

    test('GuideSession while staying at the end of the next leg does not '
        'advance the leg', () async {
      final s = await stayAtVia(
        route: viaItinerary([
          walk('코엑스', 37.5, 37.501, 0, 5, stay: true),
          walk('중간', 37.501, 37.502, 35, 40),
          walk('도착지', 37.502, 37.503, 40, 45),
        ], 45),
      );
      await push(_pos(37.502, 127.0));

      expect(s.staying, isTrue);
      expect(s.tracker.index, 1);
    });

    test('GuideSession at the stay end time ends the stay', () async {
      final s = await stayAtVia();
      clock = at(40);
      await push(_pos(37.501, 127.0));

      expect(s.staying, isFalse);
    });

    // 09:20 출발은 계획(09:35)보다 이르므로 밀린 시간이 없다.
    test('GuideSession endStay ends the stay and measures the arrival from '
        'the departure now', () async {
      final s = await stayAtVia();
      clock = at(20);
      s.endStay();

      expect(s.staying, isFalse);
      expect(s.eta, DateTime(2026, 9, 20, 9, 40));
    });

    test('GuideSession resumed from a guide saved during a stay keeps '
        'staying until the saved time', () async {
      await stayAtVia();
      final saved = await store.load(now: at(10));
      final resumed = GuideSession.resume(
        saved!,
        api: api,
        speak: (_) async {},
      );

      expect(resumed.staying, isTrue);
      expect(resumed.stayUntil, DateTime(2026, 9, 20, 9, 40));

      resumed.dispose();
    });

    // 도보 재탐색 응답에는 체류 표식이 없다.
    test('GuideSession replanning on the way to a stay via still starts the '
        'stay at the new leg end and saves the stay mark', () async {
      api.planGate = Completer<PlanResult>();
      final s = await startAt(3);
      await push(_pos(37.5005, 127.0015), count: 5); // 첫 도보 경로선에서 약 130m
      api.planGate!.complete(
        PlanResult(
          itineraries: [
            viaItinerary([walk('코엑스', 37.5005, 37.501, 3, 6)], 6),
          ],
        ),
      );
      await pumpEventQueue();
      clock = at(10);
      await push(_pos(37.501, 127.0));

      expect(api.planCalls, 1);
      expect(s.staying, isTrue);
      expect((await store.load(now: at(10)))!.legs.first.stayVia, 1);
    });

    test('GuideSession while staying near the destination does not end the '
        'trip', () async {
      final s = await stayAtVia(
        route: viaItinerary([
          walk('코엑스', 37.5, 37.501, 0, 5, stay: true),
          walk('도착지', 37.501, 37.5012, 35, 36),
        ], 36),
      );
      await push(_pos(37.5012, 127.0), count: 3); // 경유지에서 약 22m 인 도착지

      expect(s.staying, isTrue);
      expect(api.ended, isEmpty);
    });

    test('GuideSession resumed after the saved stay time has passed ends '
        'the stay on start', () async {
      await stayAtVia();
      final saved = (await store.load(now: at(10)))!;
      // resume 은 기기 시계를 쓰므로 체류 끝을 지금보다 과거로 둔다.
      final resumed = GuideSession.resume(
        GuideSnapshot(
          tripId: saved.tripId,
          request: saved.request,
          itinerary: saved.itinerary,
          legs: saved.legs,
          legIndex: saved.legIndex,
          shift: saved.shift,
          startedAt: saved.startedAt,
          stayUntil: DateTime.now().subtract(const Duration(minutes: 20)),
        ),
        api: api,
        speak: (_) async {},
      );
      await resumed.start();

      expect(resumed.staying, isFalse);

      resumed.dispose();
    });

    test('GuideSession prevLeg while staying ends the stay', () async {
      final s = await stayAtVia();
      s.prevLeg();

      expect(s.staying, isFalse);
      expect(s.tracker.index, 0);
    });
  });

  group('대중교통에서 내리기 전 탈것 안(이슈 #133)', () {
    // 관측 시각은 기기 시계, 확정·감쇠 시각은 세션 시계다. 세션 시계를 기기 시계(t0)보다 앞으로 옮겨 가며 잰다.
    late DateTime t0;
    late DateTime clock;

    setUp(() {
      t0 = DateTime.now();
      clock = t0.add(const Duration(minutes: 1));
    });

    /// 활동 인식 모의: IN_VEHICLE 을 먼저 주고, 돌려준 함수로 뒤 판정(STILL 등)을 흘린다.
    void Function(String type) mockActivity() {
      const actMethod = MethodChannel('flutter_activity_recognition/method');
      const actEvents = EventChannel('flutter_activity_recognition/updates');
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      MockStreamHandlerEventSink? events;
      messenger.setMockMethodCallHandler(actMethod, (_) async => 'GRANTED');
      messenger.setMockStreamHandler(
        actEvents,
        MockStreamHandler.inline(
          onListen: (_, sink) {
            events = sink;
            sink.success(
              jsonEncode({'type': 'IN_VEHICLE', 'confidence': 'HIGH'}),
            );
          },
        ),
      );
      addTearDown(() {
        messenger.setMockMethodCallHandler(actMethod, null);
        messenger.setMockStreamHandler(actEvents, null);
      });
      return (type) =>
          events!.success(jsonEncode({'type': type, 'confidence': 'HIGH'}));
    }

    /// 탈것 안으로 확정된 안내. 활동 판정은 20초 이어져야 확정되므로 세션 시계가 1분 앞이라 첫 표본에서 확정된다.
    Future<GuideSession> ride(List<Map<String, dynamic>> legs) async {
      mockActivity();
      return startSession(legs, clock: () => clock);
    }

    /// 지하철 구간 중간에서 탈것 안으로 확정된 뒤 정지가 2분 이어져 t0+3분에 확정 활동이 미상으로 감쇠한 안내.
    Future<GuideSession> rideUntilDecayed() async {
      final emit = mockActivity();
      final s = await startSession(_subwayThenWalk, clock: () => clock);
      await push(_pos(37.5005, 127.0));
      emit('STILL');
      await pumpEventQueue();
      clock = t0.add(const Duration(minutes: 3));
      await push(_pos(37.5005, 127.0));
      return s;
    }

    /// 위치 표본 없이 10초 점검만으로 같은 감쇠까지 간 안내. 지하철은 t0+1분~t0+4분이다.
    Future<GuideSession> tickUntilDecayed(WidgetTester tester) async {
      final emit = mockActivity();
      final s = await startTicking(tester, [
        {
          ..._subwayJson(37.501),
          'start': t0.add(const Duration(minutes: 1)).toIso8601String(),
          'end': t0.add(const Duration(minutes: 4)).toIso8601String(),
        },
        {..._legJson(to: '도착지', toLatitude: 37.502), 'from_latitude': 37.501},
      ], () => clock);
      await tick(tester);
      emit('STILL');
      await settle(tester);
      clock = t0.add(const Duration(minutes: 3));
      await tick(tester);
      return s;
    }

    test('GuideSession 1 minute after the vehicle activity decays does not '
        'advance at the subway end by position', () async {
      final s = await rideUntilDecayed();
      clock = t0.add(const Duration(minutes: 4));
      await push(_pos(37.50095, 127.0)); // 지하철 끝점에서 약 6m

      expect(s.activity, 'unknown');
      expect(s.tracker.index, 0);
    });

    test('GuideSession over 2 minutes after the vehicle activity decays '
        'advances at the subway end by position', () async {
      final s = await rideUntilDecayed();
      clock = t0.add(const Duration(minutes: 5, seconds: 10));
      await push(_pos(37.50095, 127.0));

      expect(s.tracker.index, 1);
    });

    testWidgets('GuideSession 90 seconds after the vehicle activity decays '
        'does not advance past the planned subway end by timetable', (
      tester,
    ) async {
      final s = await tickUntilDecayed(tester);
      clock = t0.add(const Duration(minutes: 4, seconds: 30));
      await tick(tester);

      expect(s.activity, 'unknown');
      expect(s.tracker.index, 0);

      await stopTicking(tester);
    });

    testWidgets('GuideSession over 2 minutes after the vehicle activity '
        'decays advances past the planned subway end by timetable', (
      tester,
    ) async {
      final s = await tickUntilDecayed(tester);
      clock = t0.add(const Duration(minutes: 5, seconds: 10));
      await tick(tester);

      expect(s.tracker.index, 1);

      await stopTicking(tester);
    });

    test('GuideSession 30 seconds after the vehicle activity decays does not '
        'end at the destination on the last walk', () async {
      final s = await rideUntilDecayed();
      s.nextLeg(); // 손으로 마지막 도보 구간으로 넘겼다
      clock = t0.add(const Duration(minutes: 3, seconds: 30));
      await push(_atDestination(), count: 3);

      expect(s.activity, 'unknown');
      expect(api.ended, isEmpty);
    });

    test('GuideSession over 2 minutes after the vehicle activity decays ends '
        'at the destination on the last walk', () async {
      final s = await rideUntilDecayed();
      s.nextLeg();
      clock = t0.add(const Duration(minutes: 5, seconds: 10));
      await push(_atDestination(), count: 3);

      expect(api.ended, ['T1']);
    });

    test('GuideSession in a vehicle at the subway end does not advance to '
        'the walk leg', () async {
      final s = await ride(_subwayThenWalk);
      await push(_pos(37.50095, 127.0)); // 지하철 끝점에서 약 6m

      expect(s.activity, 'vehicle');
      expect(s.tracker.index, 0);
    });

    test('GuideSession in a vehicle on the walk after a subway does not '
        'replan for positions off the walking route', () async {
      // 지하철(37.50→37.52) → 도보(→37.5215 대여소) → 따릉이(→37.53)
      final s = await ride([
        _subwayJson(37.52),
        {..._legJson(to: '대여소', toLatitude: 37.5215), 'from_latitude': 37.52},
        {
          ..._legJson(to: '도착지', toLatitude: 37.53),
          'from_latitude': 37.5215,
          'mode': 'BICYCLE',
          'rented_bike': true,
        },
      ]);
      s.nextLeg(); // 열차 안에서 손으로 도보 구간으로 넘겼다
      // 따릉이 경로선 위로 튄 위치(도보 경로선에서 약 400m)
      await push(_pos(37.525, 127.0, acc: 49), count: 5);
      // 지하철 선 위(도보 경로선에서 약 560m)
      await push(_pos(37.515, 127.0, acc: 30), count: 5);

      expect(s.activity, 'vehicle');
      expect(s.tracker.index, 1);
      expect(api.planCalls, 0);
    });

    test('GuideSession in a vehicle on the last walk after a subway does not '
        'end at the destination', () async {
      final s = await ride(_subwayThenWalk);
      s.nextLeg();
      await push(_atDestination(), count: 3);

      expect(s.activity, 'vehicle');
      expect(api.ended, isEmpty);
    });

    test('GuideSession in a vehicle on the walk after a subway does not '
        'advance the walk step at the next corner', () async {
      final s = await ride([
        _subwayJson(37.52),
        {
          ..._legJson(to: '도착지', toLatitude: 37.5215),
          'from_latitude': 37.52,
          'steps': [
            {
              'direction': 'DEPART',
              'distance_meters': 100,
              'latitude': 37.52,
              'longitude': 127.0,
            },
            {
              'direction': 'LEFT',
              'distance_meters': 60,
              'latitude': 37.5209,
              'longitude': 127.0,
            },
            {
              'direction': 'RIGHT',
              'distance_meters': 60,
              'latitude': 37.5209,
              'longitude': 127.0007,
            },
          ],
        },
      ]);
      s.nextLeg();
      await push(_pos(37.5209, 127.0)); // 첫 모퉁이(LEFT) 위

      expect(s.activity, 'vehicle');
      expect(s.instr.cueKey, 'L1:T1');
    });
  });
}
