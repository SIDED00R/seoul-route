import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

void main() {
  useGuideFixture();

  _registerAutomaticEndTests();
  _registerArrivalGuardTests();
  _registerArrivalLateEventTests();
  _registerEndRequestTests();
  _registerBuildingExitTests();
}

void _registerBuildingExitTests() {
  // 08:55 에 나서 5분 뒤 밖에 나오고 09:05 에 닿는 여정을 08:59 에 켠다.
  test('GuideSession started after the planned departure from a building '
      'shifts the arrival by the delay', () {
    final session = GuideSession(
      api: api,
      request: guideRequest.copyWithBuildingSeconds(
        originSeconds: 300,
        destinationSeconds: 0,
      ),
      itinerary: Itinerary.fromJson({
        ...makeItineraryJson(oneLeg),
        'start': '2026-09-20T08:55:00+09:00',
      }),
      clock: () => DateTime.parse('2026-09-20T08:59:00+09:00'),
    );

    expect(session.arrival, DateTime.parse('2026-09-20T09:09:00+09:00'));
  });
}

void _registerAutomaticEndTests() {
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

  test('GuideSession arriving without a connection ends and says the samples '
      'will be sent later', () async {
    api.isOffline = true;
    final session = await startSession(oneLeg);
    await push(makePositionAtDestination(), count: 3);

    expect(session.ended, isTrue);
    expect(session.status, contains(GuideSession.unsentNotice));
    expect(geolocator.controller.hasListener, isFalse);
    expect(await store.load(), isNull);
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

    expect(session.ending, isFalse);
  });
}

void _registerArrivalLateEventTests() {
  test('GuideSession arriving while a replan is pending discards the late '
      'replan result', () async {
    api.planGate = Completer<PlanResult>();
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

  test('GuideSession waiting for the end response does not upload samples '
      'received after the arrival', () async {
    api.endGate = Completer<void>();
    await startSession(oneLeg);
    await pushStampedAtDestination(5); // 셋째가 도착 확정
    api.endGate!.complete();
    await pumpEventQueue();

    expect(api.uploaded.map((sample) => sample.timestamp), [
      DateTime(2026, 9, 20, 9, 4, 0),
      DateTime(2026, 9, 20, 9, 4, 5),
      DateTime(2026, 9, 20, 9, 4, 10),
    ]);
  });
}

void _registerEndRequestTests() {
  test('GuideSession end called again while ending sends one end '
      'request', () async {
    api.endGate = Completer<void>();
    final session = await startSession(oneLeg);
    await pushStampedAtDestination(1);
    final first = session.end();
    final second = session.end();
    api.endGate!.complete();

    expect(await first, {'samples': 3});
    expect(await second, {'samples': 3});
    expect(api.ended, ['T1']);
  });

  test('GuideSession replaced while its end request is pending does not '
      'remove the next guide when the response arrives', () async {
    api.endGate = Completer<void>();
    final old = await startSession(oneLeg);
    await pushStampedAtDestination(1);
    final ending = old.end();
    await pumpEventQueue();
    final fresh = await startSession(oneLeg); // 앞 안내를 놓는다(dispose)
    api.endGate!.complete();
    await ending;
    await pumpEventQueue();

    expect((await store.load())?.startedAt, fresh.startedAt);
    expect(fresh.ended, isFalse);
  });
}
