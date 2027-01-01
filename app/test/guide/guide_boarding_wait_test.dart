import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/guide_store.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

final _departure = DateTime.parse('2026-09-20T09:00:00+09:00');

/// 약 3.3km 를 네 정거장에 가는 지하철 구간. 정차는 2분 간격이다.
final _fourStops = {
  ...makeSubwayJson(37.53),
  'next_stop': '역1',
  'end': '2026-09-20T09:08:00+09:00',
  'stops': [
    _makeStop('역1', 37.508, 120),
    _makeStop('역2', 37.516, 240),
    _makeStop('역3', 37.524, 360),
  ],
};

Map<String, dynamic> _makeStop(
  String name,
  double latitude,
  int offsetSeconds,
) => {
  'name': name,
  'latitude': latitude,
  'longitude': 127.0,
  'offset_seconds': offsetSeconds,
};

void main() {
  useGuideFixture();

  _registerWaitingTests();
  _registerLeavingTests();
  _registerEarlierTrainTests();
  _registerResumedRideTests();
}

void _registerWaitingTests() {
  // 정확도 70m 는 기다리는지 판정하기에는 충분하지만 경로선에 대어 정거장을 세기에는 부정확하다.
  test('GuideSession leaving the platform after waiting past the planned stops '
      'with imprecise positions counts every stop', () async {
    var clock = _departure;
    final session = await startSession([_fourStops], clock: () => clock);
    clock = _departure.add(const Duration(minutes: 5));
    await push(makePosition(37.5, 127.0, accuracyMeters: 70));
    expect(session.waitingToBoard, isTrue);

    clock = _departure.add(const Duration(minutes: 5, seconds: 30));
    await push(makePosition(37.504, 127.0, accuracyMeters: 70));
    expect(session.waitingToBoard, isFalse);
    expect(session.instruction.headline, contains('4정거장'));
  });

  // 승강장에서 위치가 끊긴 채 열차가 4분 늦는다. 시간표만 보면 그 전에 떠난 것으로 보고 다음 열차를 지운다.
  testWidgets('GuideSession without positions waits until the late live train '
      'comes', (tester) async {
    var clock = _departure;
    api.liveArrivals = [_departure.add(const Duration(minutes: 4))];
    final session = await startTicking(tester, [_fourStops], () => clock);
    clock = _departure.add(const Duration(minutes: 2));
    await tester.pump(GuideSession.tickInterval);
    expect(session.waitingToBoard, isTrue);
    expect(session.arrival, _departure.add(const Duration(minutes: 9)));
    // 앱이 죽었다 살아나도 늦은 만큼을 잃지 않는다.
    final saved = await store.load(now: clock);
    expect(saved!.shift, const Duration(minutes: 4));

    clock = _departure.add(const Duration(minutes: 5));
    await tester.pump(GuideSession.tickInterval);
    expect(session.waitingToBoard, isFalse);
    expect(session.instruction.headline, contains('4정거장'));
    ActiveGuide.instance.clear();
  });
}

void _registerLeavingTests() {
  // 탄 차가 목록에서 사라져 9분 뒤의 다음 차만 보이는데 2분에 떠난다.
  test('GuideSession leaving before the listed ride measures the delay from '
      'the leaving', () async {
    var clock = _departure;
    api.liveArrivals = [_departure.add(const Duration(minutes: 9))];
    final session = await startSession([_fourStops], clock: () => clock);
    await push(makePosition(37.5, 127.0));
    expect(session.tracker.shift, const Duration(minutes: 9));

    clock = _departure.add(const Duration(minutes: 2));
    await push(makePosition(37.504, 127.0));
    clock = clock.add(const Duration(seconds: 10));
    await push(makePosition(37.506, 127.0));
    expect(session.waitingToBoard, isFalse);
    expect(session.tracker.shift, const Duration(minutes: 2));
  });

  test('GuideSession first positioned away from the station measures the delay '
      'from there', () async {
    var clock = _departure;
    api.liveArrivals = [_departure.add(const Duration(minutes: 9))];
    final session = await startSession([_fourStops], clock: () => clock);

    clock = _departure.add(const Duration(minutes: 2));
    await push(makePosition(37.504, 127.0));
    clock = clock.add(const Duration(seconds: 10));
    await push(makePosition(37.506, 127.0));
    expect(session.tracker.shift, const Duration(minutes: 2));
  });
}

void _registerEarlierTrainTests() {
  // 계획한 출발 30초 뒤에 들어와 시간표의 다음 열차(10분)로 잡았다가, 3분에 오는 늦은 앞 열차로 바뀐다.
  testWidgets('GuideSession with an earlier live train counts the stops from '
      'it', (tester) async {
    var clock = _departure.add(const Duration(seconds: 30));
    api.liveArrivals = [_departure.add(const Duration(minutes: 3))];
    final session = await startTicking(tester, [
      {
        ..._fourStops,
        'next_departures': ['2026-09-20T09:10:00+09:00'],
      },
    ], () => clock);
    await tester.pump(GuideSession.tickInterval);
    expect(session.tracker.shift, const Duration(minutes: 3));

    clock = _departure.add(const Duration(minutes: 9, seconds: 30));
    await tester.pump(GuideSession.tickInterval);
    expect(session.instruction.headline, startsWith('다음 역에서'));
    ActiveGuide.instance.clear();
  });
}

void _registerResumedRideTests() {
  // 되살린 안내는 기기 시계를 쓴다. 도착 정보는 아직 승강장에 있는 것처럼 다음 열차를 준다.
  testWidgets('GuideSession resumed ten minutes into the ride keeps the ride '
      'and its delay', (tester) async {
    final now = DateTime.now();
    final itinerary = Itinerary.fromJson(
      makeItineraryJson([
        {
          ..._fourStops,
          'start': now.subtract(const Duration(minutes: 10)).toIso8601String(),
          'end': now.add(const Duration(minutes: 10)).toIso8601String(),
        },
      ]),
    );
    api.liveArrivals = [now.add(const Duration(minutes: 4))];
    final session = GuideSession.resume(
      GuideSnapshot(
        tripId: 'T1',
        request: guideRequest,
        itinerary: itinerary,
        legs: itinerary.legs,
        legIndex: 0,
        shift: Duration.zero,
        startedAt: now.subtract(const Duration(minutes: 15)),
      ),
      api: api,
      speak: (_) async {},
    );
    ActiveGuide.instance.set(session);
    unawaited(session.start());
    await settle(tester);
    await tester.pump(GuideSession.tickInterval);

    expect(session.waitingToBoard, isFalse);
    expect(session.tracker.shift, Duration.zero);
    ActiveGuide.instance.clear();
  });
}
