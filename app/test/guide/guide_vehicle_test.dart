import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/guide_session.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

// 안내는 _start 에 시작하고, 세션 시계(_clock)를 앞으로 옮겨 가며 잰다.
late DateTime _start;
late DateTime _clock;

void main() {
  useGuideFixture();

  _registerVehicleTests();
}

void _registerVehicleTests() {
  // 이슈 #133
  group('In a vehicle before getting off transit', () {
    setUp(() {
      _start = DateTime.now();
      _clock = _start;
    });

    _registerDecayedPositionTests();
    _registerDecayedTimetableTests();
    _registerDecayedDestinationTests();
    _registerVehicleSubwayEndTests();
    _registerVehicleAfterSubwayTests();
    _registerVehicleWalkStepTests();
  });
}

/// 활동 인식 모의: IN_VEHICLE 을 먼저 주고, 돌려준 함수로 뒤 판정(STILL 등)을 흘린다.
void Function(String type) _mockActivity() {
  const activityMethod = MethodChannel('flutter_activity_recognition/method');
  const activityEvents = EventChannel('flutter_activity_recognition/updates');
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  MockStreamHandlerEventSink? events;
  messenger.setMockMethodCallHandler(activityMethod, (_) async => 'GRANTED');
  messenger.setMockStreamHandler(
    activityEvents,
    MockStreamHandler.inline(
      onListen: (_, sink) {
        events = sink;
        sink.success(jsonEncode({'type': 'IN_VEHICLE', 'confidence': 'HIGH'}));
      },
    ),
  );
  addTearDown(() {
    messenger.setMockMethodCallHandler(activityMethod, null);
    messenger.setMockStreamHandler(activityEvents, null);
  });
  return (type) =>
      events!.success(jsonEncode({'type': type, 'confidence': 'HIGH'}));
}

/// 탈것 안으로 확정될 안내. 활동 판정은 20초 이어져야 확정되므로 시작하고 1분 뒤로 옮겨 첫 표본에서 확정되게 한다.
Future<GuideSession> _ride(List<Map<String, dynamic>> legs) async {
  _mockActivity();
  final session = await startSession(legs, clock: () => _clock);
  _clock = _start.add(const Duration(minutes: 1));
  return session;
}

/// 지하철 구간 중간에서 탈것 안으로 확정된 뒤 정지가 2분 이어져 _start+3분에 확정 활동이 미상으로 감쇠한 안내.
Future<GuideSession> _rideUntilDecayed() async {
  final emit = _mockActivity();
  final session = await startSession(subwayThenWalk, clock: () => _clock);
  _clock = _start.add(const Duration(minutes: 1));
  await push(makePosition(37.5005, 127.0));
  emit('STILL');
  await pumpEventQueue();
  _clock = _start.add(const Duration(minutes: 3));
  await push(makePosition(37.5005, 127.0));
  return session;
}

/// 위치 표본 없이 10초 점검만으로 같은 감쇠까지 간 안내. 지하철은 _start+1분~_start+4분이다.
Future<GuideSession> _tickUntilDecayed(WidgetTester tester) async {
  final emit = _mockActivity();
  final session = await startTicking(tester, [
    {
      ...makeSubwayJson(37.501),
      'start': _start.add(const Duration(minutes: 1)).toIso8601String(),
      'end': _start.add(const Duration(minutes: 4)).toIso8601String(),
    },
    {...makeLegJson(to: '도착지', toLatitude: 37.502), 'from_latitude': 37.501},
  ], () => _clock);
  _clock = _start.add(const Duration(minutes: 1));
  await tick(tester);
  emit('STILL');
  await settle(tester);
  _clock = _start.add(const Duration(minutes: 3));
  await tick(tester);
  return session;
}

void _registerDecayedPositionTests() {
  test('GuideSession 1 minute after the vehicle activity decays does not '
      'advance at the subway end by position', () async {
    final session = await _rideUntilDecayed();
    _clock = _start.add(const Duration(minutes: 4));
    await push(makePosition(37.50095, 127.0)); // 지하철 끝점에서 약 6m

    expect(session.activity, 'unknown');
    expect(session.tracker.index, 0);
  });

  test('GuideSession over 2 minutes after the vehicle activity decays '
      'advances at the subway end by position', () async {
    final session = await _rideUntilDecayed();
    _clock = _start.add(const Duration(minutes: 5, seconds: 10));
    await push(makePosition(37.50095, 127.0));

    expect(session.tracker.index, 1);
  });
}

void _registerDecayedTimetableTests() {
  testWidgets('GuideSession 90 seconds after the vehicle activity decays '
      'does not advance past the planned subway end by timetable', (
    tester,
  ) async {
    final session = await _tickUntilDecayed(tester);
    _clock = _start.add(const Duration(minutes: 4, seconds: 30));
    await tick(tester);

    expect(session.activity, 'unknown');
    expect(session.tracker.index, 0);

    await stopTicking(tester);
  });

  testWidgets('GuideSession over 2 minutes after the vehicle activity '
      'decays advances past the planned subway end by timetable', (
    tester,
  ) async {
    final session = await _tickUntilDecayed(tester);
    _clock = _start.add(const Duration(minutes: 5, seconds: 10));
    await tick(tester);

    expect(session.tracker.index, 1);

    await stopTicking(tester);
  });
}

void _registerDecayedDestinationTests() {
  test('GuideSession 30 seconds after the vehicle activity decays does not '
      'end at the destination on the last walk', () async {
    final session = await _rideUntilDecayed();
    session.goToNextLeg(); // 손으로 마지막 도보 구간으로 넘겼다
    _clock = _start.add(const Duration(minutes: 3, seconds: 30));
    await push(makePositionAtDestination(), count: 3);

    expect(session.activity, 'unknown');
    expect(api.ended, isEmpty);
  });

  test('GuideSession over 2 minutes after the vehicle activity decays ends '
      'at the destination on the last walk', () async {
    final session = await _rideUntilDecayed();
    session.goToNextLeg();
    _clock = _start.add(const Duration(minutes: 5, seconds: 10));
    await push(makePositionAtDestination(), count: 3);

    expect(api.ended, ['T1']);
  });
}

void _registerVehicleSubwayEndTests() {
  test('GuideSession in a vehicle at the subway end does not advance to '
      'the walk leg', () async {
    final session = await _ride(subwayThenWalk);
    await push(makePosition(37.50095, 127.0)); // 지하철 끝점에서 약 6m

    expect(session.activity, 'vehicle');
    expect(session.tracker.index, 0);
  });
}

void _registerVehicleAfterSubwayTests() {
  test('GuideSession in a vehicle on the walk after a subway does not '
      'replan for positions off the walking route', () async {
    // 지하철(37.50→37.52) → 도보(→37.5215 대여소) → 따릉이(→37.53)
    final session = await _ride([
      makeSubwayJson(37.52),
      {...makeLegJson(to: '대여소', toLatitude: 37.5215), 'from_latitude': 37.52},
      {
        ...makeLegJson(to: '도착지', toLatitude: 37.53),
        'from_latitude': 37.5215,
        'mode': 'BICYCLE',
        'rented_bike': true,
      },
    ]);
    session.goToNextLeg(); // 열차 안에서 손으로 도보 구간으로 넘겼다
    // 따릉이 경로선 위로 튄 위치(도보 경로선에서 약 400m)
    await push(makePosition(37.525, 127.0, accuracyMeters: 49), count: 5);
    // 지하철 선 위(도보 경로선에서 약 560m)
    await push(makePosition(37.515, 127.0, accuracyMeters: 30), count: 5);

    expect(session.activity, 'vehicle');
    expect(session.tracker.index, 1);
    expect(api.planCalls, 0);
  });

  test('GuideSession in a vehicle on the last walk after a subway does not '
      'end at the destination', () async {
    final session = await _ride(subwayThenWalk);
    session.goToNextLeg();
    await push(makePositionAtDestination(), count: 3);

    expect(session.activity, 'vehicle');
    expect(api.ended, isEmpty);
  });
}

void _registerVehicleWalkStepTests() {
  test('GuideSession in a vehicle on the walk after a subway does not '
      'advance the walk step at the next corner', () async {
    final session = await _ride([
      makeSubwayJson(37.52),
      {
        ...makeLegJson(to: '도착지', toLatitude: 37.5215),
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
    session.goToNextLeg();
    await push(makePosition(37.5209, 127.0)); // 첫 모퉁이(LEFT) 위

    expect(session.activity, 'vehicle');
    expect(session.instruction.cueKey, 'L1:T1');
  });
}
