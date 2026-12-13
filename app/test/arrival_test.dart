import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/arrival_detector.dart';

void main() {
  test('ArrivalDetector update with three consecutive samples inside 40m '
      'returns true on the third', () {
    final d = ArrivalDetector();
    expect(d.update(40, 50), isFalse);
    expect(d.update(40, 50), isFalse);
    expect(d.update(40, 50), isTrue);
  });

  test(
    'ArrivalDetector update with a sample outside 40m restarts the count',
    () {
      final d = ArrivalDetector();
      d.update(40, 8);
      d.update(40, 8);
      expect(d.update(41, 8), isFalse);
      expect(d.update(40, 8), isFalse);
      expect(d.update(40, 8), isFalse);
      expect(d.update(40, 8), isTrue);
    },
  );

  test('ArrivalDetector update with accuracy over 50m '
      'neither counts nor resets', () {
    final d = ArrivalDetector();
    d.update(20, 8);
    expect(d.update(20, 51), isFalse);
    expect(d.update(500, 51), isFalse);
    expect(d.update(20, 8), isFalse);
    expect(d.update(20, 8), isTrue);
  });

  test('ArrivalDetector update after arrival returns false', () {
    final d = ArrivalDetector();
    d.update(10, 8);
    d.update(10, 8);
    expect(d.update(10, 8), isTrue);
    expect(d.update(10, 8), isFalse);
  });

  test('ArrivalDetector reset after arrival allows arrival again', () {
    final d = ArrivalDetector();
    d.update(10, 8);
    d.update(10, 8);
    d.update(10, 8);
    d.reset();
    expect(d.update(10, 8), isFalse);
    expect(d.update(10, 8), isFalse);
    expect(d.update(10, 8), isTrue);
  });
}
