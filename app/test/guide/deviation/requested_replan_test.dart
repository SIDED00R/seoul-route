import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

import '../../support/guide_harness.dart';
import '../../support/guide_lifecycle_fixture.dart';

void main() {
  useGuideFixture();

  _registerOldPositionTests();
  _registerInaccuratePositionTests();
}

/// 위치를 받고 age 가 지난 뒤 다시 찾기를 누른다. 안내가 새로 찾은 경로로 바뀌었는지 돌려준다.
Future<bool> _searchAgainAfter(
  Duration age, {
  double accuracyMeters = 8,
}) async {
  var now = DateTime(2026, 9, 20, 9);
  final session = await startSession(twoLegs, clock: () => now);
  await push(makePosition(37.5005, 127.0, accuracyMeters: accuracyMeters));
  api.planGate = Completer()
    ..complete(
      PlanResult(itineraries: [Itinerary.fromJson(makeItineraryJson(oneLeg))]),
    );
  final before = session.tracker.legs.toList();
  now = now.add(age);
  await session.searchAgain();
  return session.tracker.legs.length != before.length;
}

void _registerOldPositionTests() {
  test('GuideSession search again with a position 20 seconds old changes the '
      'route', () async {
    expect(await _searchAgainAfter(const Duration(seconds: 20)), isTrue);
  });

  test('GuideSession search again with a position 21 seconds old keeps the '
      'route', () async {
    expect(await _searchAgainAfter(const Duration(seconds: 21)), isFalse);
  });
}

void _registerInaccuratePositionTests() {
  test('GuideSession search again with a 101m accuracy position keeps the '
      'route', () async {
    expect(
      await _searchAgainAfter(Duration.zero, accuracyMeters: 101),
      isFalse,
    );
  });
}
