import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/guide_session.dart';

import 'support/guide_harness.dart';
import 'support/guide_lifecycle_fixture.dart';

void main() {
  useGuideFixture();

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
      final s = await startSession(subwayThenWalk, clock: () => clock);
      await push(position(37.5005, 127.0));
      emit('STILL');
      await pumpEventQueue();
      clock = t0.add(const Duration(minutes: 3));
      await push(position(37.5005, 127.0));
      return s;
    }

    /// 위치 표본 없이 10초 점검만으로 같은 감쇠까지 간 안내. 지하철은 t0+1분~t0+4분이다.
    Future<GuideSession> tickUntilDecayed(WidgetTester tester) async {
      final emit = mockActivity();
      final s = await startTicking(tester, [
        {
          ...subwayJson(37.501),
          'start': t0.add(const Duration(minutes: 1)).toIso8601String(),
          'end': t0.add(const Duration(minutes: 4)).toIso8601String(),
        },
        {...legJson(to: '도착지', toLatitude: 37.502), 'from_latitude': 37.501},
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
      await push(position(37.50095, 127.0)); // 지하철 끝점에서 약 6m

      expect(s.activity, 'unknown');
      expect(s.tracker.index, 0);
    });

    test('GuideSession over 2 minutes after the vehicle activity decays '
        'advances at the subway end by position', () async {
      final s = await rideUntilDecayed();
      clock = t0.add(const Duration(minutes: 5, seconds: 10));
      await push(position(37.50095, 127.0));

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
      await push(atDestination(), count: 3);

      expect(s.activity, 'unknown');
      expect(api.ended, isEmpty);
    });

    test('GuideSession over 2 minutes after the vehicle activity decays ends '
        'at the destination on the last walk', () async {
      final s = await rideUntilDecayed();
      s.nextLeg();
      clock = t0.add(const Duration(minutes: 5, seconds: 10));
      await push(atDestination(), count: 3);

      expect(api.ended, ['T1']);
    });

    test('GuideSession in a vehicle at the subway end does not advance to '
        'the walk leg', () async {
      final s = await ride(subwayThenWalk);
      await push(position(37.50095, 127.0)); // 지하철 끝점에서 약 6m

      expect(s.activity, 'vehicle');
      expect(s.tracker.index, 0);
    });

    test('GuideSession in a vehicle on the walk after a subway does not '
        'replan for positions off the walking route', () async {
      // 지하철(37.50→37.52) → 도보(→37.5215 대여소) → 따릉이(→37.53)
      final s = await ride([
        subwayJson(37.52),
        {...legJson(to: '대여소', toLatitude: 37.5215), 'from_latitude': 37.52},
        {
          ...legJson(to: '도착지', toLatitude: 37.53),
          'from_latitude': 37.5215,
          'mode': 'BICYCLE',
          'rented_bike': true,
        },
      ]);
      s.nextLeg(); // 열차 안에서 손으로 도보 구간으로 넘겼다
      // 따릉이 경로선 위로 튄 위치(도보 경로선에서 약 400m)
      await push(position(37.525, 127.0, accuracy: 49), count: 5);
      // 지하철 선 위(도보 경로선에서 약 560m)
      await push(position(37.515, 127.0, accuracy: 30), count: 5);

      expect(s.activity, 'vehicle');
      expect(s.tracker.index, 1);
      expect(api.planCalls, 0);
    });

    test('GuideSession in a vehicle on the last walk after a subway does not '
        'end at the destination', () async {
      final s = await ride(subwayThenWalk);
      s.nextLeg();
      await push(atDestination(), count: 3);

      expect(s.activity, 'vehicle');
      expect(api.ended, isEmpty);
    });

    test('GuideSession in a vehicle on the walk after a subway does not '
        'advance the walk step at the next corner', () async {
      final s = await ride([
        subwayJson(37.52),
        {
          ...legJson(to: '도착지', toLatitude: 37.5215),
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
      await push(position(37.5209, 127.0)); // 첫 모퉁이(LEFT) 위

      expect(s.activity, 'vehicle');
      expect(s.instr.cueKey, 'L1:T1');
    });
  });
}
