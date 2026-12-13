import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/step_tracker.dart';
import 'package:seoul_route/models/leg_detail.dart';

// 경도 0.0001도 ≈ 8.8m(위도 37.5), 위도 0.0001도 ≈ 11.1m.
WalkStep step(
  String direction,
  double lat,
  double lon,
  double distanceMeters, {
  String street = '',
}) => WalkStep(
  direction: direction,
  lat: lat,
  lon: lon,
  distanceMeters: distanceMeters,
  street: street,
);

void main() {
  // 북쪽으로 222m 가서 우회전, 동쪽으로 88m 가서 다시 우회전, 남쪽으로 111m 가서 도착.
  final steps = [
    step('DEPART', 37.5, 127.0, 222, street: '테헤란로'),
    step('RIGHT', 37.502, 127.0, 88),
    step('RIGHT', 37.502, 127.001, 111),
  ];
  StepTracker tracker() => StepTracker(steps, endLat: 37.501, endLon: 127.001);

  test(
    'StepTracker update within 15m of the next corner advances one step',
    () {
      final t = tracker();
      expect(t.update(37.5005, 127.0), isFalse);
      expect(t.index, 0);
      expect(t.update(37.50186, 127.0), isFalse); // 모퉁이에서 16m
      expect(t.index, 0);
      expect(t.update(37.50188, 127.0), isTrue); // 13m
      expect(t.index, 1);
    },
  );

  test('StepTracker update at the second corner advances two steps', () {
    final t = tracker();
    expect(t.update(37.502, 127.001), isTrue);
    expect(t.index, 2);
  });

  test('StepTracker update on a later step segment after a missed corner '
      'jumps to that step and never goes back', () {
    final t = tracker();
    // 마지막 단계(남쪽으로 내려가는 선분) 위이고 첫 단계 선분에서 88m 떨어진 지점
    expect(t.update(37.5015, 127.001), isTrue);
    expect(t.index, 2);
    expect(t.update(37.5015, 127.001), isFalse); // 같은 자리면 그대로
    expect(t.update(37.5, 127.0), isFalse); // 되돌아가도 단계는 뒤로 가지 않는다
    expect(t.index, 2);
  });

  test('StepTracker remainMeters farther than the step length '
      'returns the step length', () {
    final t = tracker();
    expect(t.remainMeters(37.5, 127.0), closeTo(222, 2)); // 출발점에서 모퉁이까지
    expect(t.remainMeters(37.49, 127.0), 222); // 훨씬 뒤에 있어도 단계 길이로 자른다
    expect(t.remainMeters(37.5018, 127.0), closeTo(22, 2));
  });

  test('StepTracker update with accuracy over 50m keeps the step', () {
    final t = tracker();
    // 정확도가 좋았다면 마지막 단계로 건너뛸 자리(3번 단계 선분 위, 1번 단계 선분에서 88m)
    expect(t.update(37.5015, 127.001, accuracyMeters: 51), isFalse);
    expect(t.index, 0);
    expect(
      t.update(37.5015, 127.001, accuracyMeters: 50),
      isTrue,
    ); // 상한(50m)까지는 쓴다
    expect(t.index, 2);
  });

  test('StepTracker update with no steps returns false', () {
    final empty = StepTracker(const [], endLat: 37.5, endLon: 127.0);
    expect(empty.update(37.5, 127.0), isFalse);
  });

  test('StepTracker remainMeters with no steps returns 0', () {
    final empty = StepTracker(const [], endLat: 37.5, endLon: 127.0);
    expect(empty.remainMeters(37.5, 127.0), 0);
  });
}
