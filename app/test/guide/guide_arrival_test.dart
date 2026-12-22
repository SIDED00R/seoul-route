import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/route/itinerary.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

void main() {
  useGuideFixture();

  _registerAutomaticEndTests();
  _registerArrivalGuardTests();
  _registerArrivalLateEventTests();
  _registerEndRequestTests();
  _registerEndRetryTests();
  _registerRetryDeadlineTests();
  _registerTickAdvanceTests();
  _registerWalkStepTests();
}

void _registerAutomaticEndTests() {
  test('GuideSession on the last leg after 3 samples within the arrival '
      'radius ends the trip by itself', () async {
    final session = await startSession(oneLeg);
    await push(makePositionAtDestination(), count: 3);

    expect(api.ended, ['T1']);
    expect(session.ended, isTrue);
  });

  // 위치 스트림은 포그라운드 서비스라, 종료 요청보다 먼저 끊으면 백그라운드 앱은 네트워크를 잃어 요청이 나가지 못한다. (회귀 #127)
  test('GuideSession ending the trip keeps the position stream until the end '
      'request succeeds', () async {
    final listeningAtRequest = <bool>[];
    api.onEnd = () => listeningAtRequest.add(geolocator.controller.hasListener);
    await startSession(oneLeg);
    await push(makePositionAtDestination(), count: 3);

    expect(listeningAtRequest, [true]);
    expect(geolocator.controller.hasListener, isFalse);
  });

  // 다시 보내는 것은 10초 점검이 맡는다.
  test('GuideSession after a failed automatic end keeps the position stream '
      'and does not send the end request again on later samples', () async {
    api.endFails = true;
    final session = await startSession(oneLeg);
    await push(makePositionAtDestination(), count: 8);

    expect(api.ended, ['T1']);
    expect(session.ended, isFalse);
    expect(geolocator.controller.hasListener, isTrue);
  });
}

void _registerArrivalGuardTests() {
  test('GuideSession after moving legs by hand restarts the arrival '
      'count', () async {
    final session = await startSession(twoLegs);
    await push(makePosition(37.50095, 127.0)); // 마지막 구간으로
    await push(makePositionAtDestination(), count: 2);
    session.goToPreviousLeg();
    session.goToNextLeg();
    await push(makePositionAtDestination(), count: 2);

    expect(api.ended, isEmpty);
  });

  test('GuideSession after arriving with the end request failing does not '
      'replan off the route', () async {
    api.endFails = true;
    api.planGate = Completer<PlanResult>();
    await startSession(oneLeg);
    await push(makePositionAtDestination(), count: 3);
    await push(makePositionOffRoute(), count: 6);

    expect(api.planCalls, 0);
  });
}

void _registerArrivalLateEventTests() {
  // 갈아 끼우면 도착 상태가 지워져 종료를 다시 보내지 않는다.
  test('GuideSession arriving while a replan is pending discards the late '
      'replan result', () async {
    api.planGate = Completer<PlanResult>();
    api.endFails = true;
    final session = await startSession(oneLeg);
    await push(makePositionOffRoute(), count: 5);
    await push(makePositionAtDestination(), count: 3);
    api.planGate!.complete(
      PlanResult(
        itineraries: [
          Itinerary.fromJson(
            makeItineraryJson([makeLegJson(to: '다시 찾은 길', toLatitude: 37.502)]),
          ),
        ],
      ),
    );
    await pumpEventQueue();

    expect(api.planCalls, 1);
    expect(api.ended, ['T1']);
    expect(session.tracker.current.toName, '도착지');
  });

  test('GuideSession after arriving with the end request failing does not '
      'upload samples received after the arrival', () async {
    api.endFails = true;
    final session = await startSession(oneLeg);
    await pushStampedAtDestination(5); // 셋째가 도착 확정
    api.endFails = false;
    await session.end();

    expect(api.uploaded.map((sample) => sample.timestamp), [
      DateTime(2026, 9, 20, 9, 4, 0),
      DateTime(2026, 9, 20, 9, 4, 5),
      DateTime(2026, 9, 20, 9, 4, 10),
    ]);
  });
}

void _registerEndRequestTests() {
  test('GuideSession replaced while its end request is pending does not '
      'remove the next guide when the response arrives', () async {
    api.endGate = Completer<void>();
    final old = await startSession(oneLeg);
    final ending = old.end();
    await pumpEventQueue();
    final fresh = await startSession(oneLeg); // 앞 안내를 놓는다(dispose)
    api.endGate!.complete();
    await ending;
    await pumpEventQueue();

    expect((await store.load())?.tripId, 'T2');
    expect(fresh.ended, isFalse);
  });

  testWidgets('GuideSession after a failed automatic end sends the end '
      'request again on the next 10 second tick', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final session = await startTicking(tester, oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 5, 10);
    await tick(tester);

    expect(api.ended, ['T1', 'T1']);
    expect(session.ended, isFalse);

    await stopTicking(tester);
  });
}

void _registerEndRetryTests() {
  testWidgets('GuideSession after a failed automatic end ends on the tick '
      'whose retry succeeds and stops retrying', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final session = await startTicking(tester, oneLeg, () => now);
    await arrive(tester);
    api.endFails = false;
    now = DateTime(2026, 9, 20, 9, 5, 10);
    await tick(tester);
    now = DateTime(2026, 9, 20, 9, 5, 20);
    await tick(tester);

    expect(api.ended, ['T1', 'T1']);
    expect(session.ended, isTrue);
    expect(geolocator.controller.hasListener, isFalse);

    await stopTicking(tester);
  });

  testWidgets('GuideSession 1 second before the arrival retry deadline keeps '
      'the position stream', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    await startTicking(tester, oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 9, 59);
    await tick(tester);

    expect(geolocator.controller.hasListener, isTrue);

    await stopTicking(tester);
  });
}

void _registerRetryDeadlineTests() {
  testWidgets('GuideSession at the arrival retry deadline stops the position '
      'stream and stops retrying without ending', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final session = await startTicking(tester, oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 10);
    await tick(tester);
    now = DateTime(2026, 9, 20, 9, 10, 10);
    await tick(tester);

    expect(geolocator.controller.hasListener, isFalse);
    expect(api.ended, ['T1', 'T1']);
    expect(session.ended, isFalse);

    await stopTicking(tester);
  });

  testWidgets('GuideSession end after the arrival retry deadline ends the '
      'trip', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final session = await startTicking(tester, oneLeg, () => now);
    await arrive(tester);
    now = DateTime(2026, 9, 20, 9, 10);
    await tick(tester);
    api.endFails = false;
    await tester.runAsync(session.end);

    expect(session.ended, isTrue);

    await stopTicking(tester);
  });
}

void _registerTickAdvanceTests() {
  testWidgets('GuideSession goToPreviousLeg after arriving stops retrying '
      'the end request', (tester) async {
    var now = DateTime(2026, 9, 20, 9, 5);
    api.endFails = true;
    final session = await startTicking(tester, twoLegs, () => now);
    geolocator.controller.add(makePosition(37.50095, 127.0)); // 마지막 구간으로
    await settle(tester);
    await arrive(tester);
    session.goToPreviousLeg();
    now = DateTime(2026, 9, 20, 9, 5, 10);
    await tick(tester);

    expect(api.ended, ['T1']);
    expect(session.tracker.index, 0);

    await stopTicking(tester);
  });

  testWidgets('GuideSession on a subway leg with no position samples '
      'advances the leg when the clock passes its planned end', (tester) async {
    var now = DateTime.parse('2026-09-20T09:00:00+09:00');
    final session = await startTicking(tester, subwayThenWalk, () => now);
    now = DateTime.parse('2026-09-20T09:05:05+09:00');
    await tick(tester);

    expect(session.tracker.index, 1);

    await stopTicking(tester);
  });
}

void _registerWalkStepTests() {
  // 화면이 정확도를 넘기지 않으면 지하에서 튄 위치가 도보 안내 단계를 넘긴다.
  test('GuideSession on a walk leg with a 100 m accuracy sample at the next '
      'corner does not advance the walk step', () async {
    final session = await startSession([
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
    await push(makePosition(37.5209, 127.0, accuracy: 100)); // 첫 모퉁이(LEFT) 위

    expect(session.instruction.cueKey, 'L0:T1');
  });
}
