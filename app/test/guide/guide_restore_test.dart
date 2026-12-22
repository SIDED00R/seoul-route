import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_restore.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/route/itinerary.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

void main() {
  useGuideFixture();

  _registerSaveTests();
  _registerResumeTests();
  _registerUnavailableLocationTests();
  _registerConcurrentGuideTests();
}

void _registerSaveTests() {
  test('GuideSession start saves the guide with its trip and leg', () async {
    await startSession(twoLegs);

    final saved = await store.load();
    expect(saved?.tripId, 'T1');
    expect(saved?.legIndex, 0);
  });

  test('GuideSession on a leg advance saves the new leg index', () async {
    await startSession(twoLegs);
    await push(makePosition(37.50095, 127.0));

    expect((await store.load())?.legIndex, 1);
  });

  test('GuideSession end removes the saved guide', () async {
    final session = await startSession(twoLegs);
    await session.end();

    expect(await store.load(), isNull);
  });

  test('GuideSession dispose removes the saved guide', () async {
    final session = await startSession(twoLegs);
    session.dispose();
    killProcess();
    await pumpEventQueue();

    expect(await store.load(), isNull);
  });
}

void _registerResumeTests() {
  // trip 을 새로 내면 앞 trip 이 열린 채 남는다.
  test('restoreGuide with a saved guide resumes at the saved leg without '
      'starting a new trip', () async {
    await startSession(twoLegs);
    await push(makePosition(37.50095, 127.0)); // 둘째 구간으로
    final saved = await store.load();
    killProcess();
    final resumed = await restoreGuide(api, store: store);

    final session = ActiveGuide.instance.current!;
    expect(resumed, isTrue);
    expect(api.startCalls, 1);
    expect(session.tracker.index, 1);
    expect(session.tracker.legs.length, 2);
    expect(session.startedAt, saved!.startedAt);
  });

  test('GuideSession end on a guide resumed by restoreGuide closes the saved '
      'trip', () async {
    await startSession(twoLegs);
    killProcess();
    await restoreGuide(api, store: store);
    await ActiveGuide.instance.current!.end();

    expect(api.ended, ['T1']);
  });
}

void _registerUnavailableLocationTests() {
  // 권한이 갖춰진 다음 실행에서 되살아나야 한다.
  test('restoreGuide without the location permission does not resume and '
      'keeps the saved guide', () async {
    await startSession(twoLegs);
    killProcess();
    geolocator.permission = LocationPermission.denied;
    final resumed = await restoreGuide(api, store: store);

    expect(resumed, isFalse);
    expect(ActiveGuide.instance.current, isNull);
    expect((await store.load())?.tripId, 'T1');
  });

  test('restoreGuide with device location off does not resume and keeps the '
      'saved guide', () async {
    await startSession(twoLegs);
    killProcess();
    geolocator.serviceEnabled = false;
    final resumed = await restoreGuide(api, store: store);

    expect(resumed, isFalse);
    expect(ActiveGuide.instance.current, isNull);
    expect((await store.load())?.tripId, 'T1');
  });
}

void _registerConcurrentGuideTests() {
  test('restoreGuide when another guide starts during the permission check '
      'keeps that guide', () async {
    await startSession(twoLegs);
    killProcess();
    final other = GuideSession(
      api: api,
      request: guideRequest,
      itinerary: Itinerary.fromJson(makeItineraryJson(oneLeg)),
      speak: (_) async {},
      store: store,
    );
    geolocator.onCheckPermission = () =>
        ActiveGuide.instance.session.value = other;
    final resumed = await restoreGuide(api, store: store);

    expect(resumed, isFalse);
    expect(ActiveGuide.instance.current, same(other));
  });
}
