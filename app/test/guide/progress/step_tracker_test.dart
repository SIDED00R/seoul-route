import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/progress/step_tracker.dart';
import 'package:seoul_route/itinerary/leg_detail.dart';

// 경도 0.0001도 ≈ 8.8m(위도 37.5), 위도 0.0001도 ≈ 11.1m.
WalkStep _makeStep(
  String direction,
  double latitude,
  double longitude,
  double distanceMeters, {
  String street = '',
  bool crosswalk = false,
}) => WalkStep(
  direction: direction,
  latitude: latitude,
  longitude: longitude,
  distanceMeters: distanceMeters,
  street: street,
  crosswalk: crosswalk,
);

void main() {
  // 북쪽으로 222m 가서 우회전, 동쪽으로 88m 가서 다시 우회전, 남쪽으로 111m 가서 도착.
  final steps = [
    _makeStep('DEPART', 37.5, 127.0, 222, street: '테헤란로'),
    _makeStep('RIGHT', 37.502, 127.0, 88),
    _makeStep('RIGHT', 37.502, 127.001, 111),
  ];
  StepTracker createTracker() =>
      StepTracker(steps, endLatitude: 37.501, endLongitude: 127.001);
  _registerCornerTests(createTracker);
  _registerRemainingMetersTests(createTracker);
  _registerAccuracyTests(createTracker);
  _registerCrosswalkTests();
}

void _registerCrosswalkTests() {
  test('StepTracker update past a crosswalk 18m aside advances one step', () {
    final tracker = StepTracker(
      [
        _makeStep('DEPART', 37.5, 127.0, 111),
        _makeStep('CONTINUE', 37.501, 127.0, 111, crosswalk: true),
        _makeStep('RIGHT', 37.502, 127.0, 88),
      ],
      endLatitude: 37.502,
      endLongitude: 127.001,
    );
    expect(tracker.update(37.5009, 127.0002), isFalse); // 11m 앞
    expect(tracker.update(37.5011, 127.0002), isTrue);
    expect(tracker.index, 1);
  });

  test('StepTracker update 44m before a crosswalk on a path that comes back '
      'keeps the step', () {
    final tracker = StepTracker(
      [
        _makeStep('DEPART', 37.5, 127.0, 111),
        _makeStep('CONTINUE', 37.501, 127.0, 89, crosswalk: true),
        _makeStep('RIGHT', 37.5002, 127.00003, 86),
      ],
      endLatitude: 37.5002,
      endLongitude: 127.001,
    );
    expect(tracker.update(37.5006, 127.00005), isFalse);
    expect(tracker.index, 0);
  });
}

void _registerCornerTests(StepTracker Function() createTracker) {
  test(
    'StepTracker update within 15m of the next corner advances one step',
    () {
      final tracker = createTracker();
      expect(tracker.update(37.5005, 127.0), isFalse);
      expect(tracker.index, 0);
      expect(tracker.update(37.50186, 127.0), isFalse); // 모퉁이에서 16m
      expect(tracker.index, 0);
      expect(tracker.update(37.50188, 127.0), isTrue); // 13m
      expect(tracker.index, 1);
    },
  );

  test('StepTracker update at the second corner advances two steps', () {
    final tracker = createTracker();
    expect(tracker.update(37.502, 127.001), isTrue);
    expect(tracker.index, 2);
  });

  test('StepTracker update on a later step segment after a missed corner '
      'jumps to that step and never goes back', () {
    final tracker = createTracker();
    // 마지막 단계(남쪽으로 내려가는 선분) 위이고 첫 단계 선분에서 88m 떨어진 지점
    expect(tracker.update(37.5015, 127.001), isTrue);
    expect(tracker.index, 2);
    expect(tracker.update(37.5015, 127.001), isFalse); // 같은 자리면 그대로
    expect(tracker.update(37.5, 127.0), isFalse); // 되돌아가도 단계는 뒤로 가지 않는다
    expect(tracker.index, 2);
  });
}

void _registerRemainingMetersTests(StepTracker Function() createTracker) {
  test('StepTracker measureRemainingMeters farther than the step length '
      'returns the step length', () {
    final tracker = createTracker();
    expect(
      tracker.measureRemainingMeters(37.5, 127.0),
      closeTo(222, 2),
    ); // 출발점에서 모퉁이까지
    expect(
      tracker.measureRemainingMeters(37.49, 127.0),
      222,
    ); // 훨씬 뒤에 있어도 단계 길이로 자른다
    expect(tracker.measureRemainingMeters(37.5018, 127.0), closeTo(22, 2));
  });
}

void _registerAccuracyTests(StepTracker Function() createTracker) {
  test('StepTracker update with accuracy over 50m keeps the step', () {
    final tracker = createTracker();
    // 정확도가 좋았다면 마지막 단계로 건너뛸 자리(3번 단계 선분 위, 1번 단계 선분에서 88m)
    expect(tracker.update(37.5015, 127.001, accuracyMeters: 51), isFalse);
    expect(tracker.index, 0);
    expect(
      tracker.update(37.5015, 127.001, accuracyMeters: 50),
      isTrue,
    ); // 상한(50m)까지는 쓴다
    expect(tracker.index, 2);
  });
}
