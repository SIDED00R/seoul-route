import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/arrival_detector.dart';

void main() {
  _registerUpdateTests();
  _registerResetTests();
}

void _registerUpdateTests() {
  test('ArrivalDetector update with three consecutive samples inside 40m '
      'returns true on the third', () {
    final detector = ArrivalDetector();
    expect(detector.update(40, 50), isFalse);
    expect(detector.update(40, 50), isFalse);
    expect(detector.update(40, 50), isTrue);
  });

  test(
    'ArrivalDetector update with a sample outside 40m restarts the count',
    () {
      final detector = ArrivalDetector();
      detector.update(40, 8);
      detector.update(40, 8);
      expect(detector.update(41, 8), isFalse);
      expect(detector.update(40, 8), isFalse);
      expect(detector.update(40, 8), isFalse);
      expect(detector.update(40, 8), isTrue);
    },
  );

  test('ArrivalDetector update with accuracy over 50m '
      'neither counts nor resets', () {
    final detector = ArrivalDetector();
    detector.update(20, 8);
    expect(detector.update(20, 51), isFalse);
    expect(detector.update(500, 51), isFalse);
    expect(detector.update(20, 8), isFalse);
    expect(detector.update(20, 8), isTrue);
  });

  test('ArrivalDetector update after arrival returns false', () {
    final detector = ArrivalDetector();
    detector.update(10, 8);
    detector.update(10, 8);
    expect(detector.update(10, 8), isTrue);
    expect(detector.update(10, 8), isFalse);
  });
}

void _registerResetTests() {
  test('ArrivalDetector reset after arrival allows arrival again', () {
    final detector = ArrivalDetector();
    detector.update(10, 8);
    detector.update(10, 8);
    detector.update(10, 8);
    detector.reset();
    expect(detector.update(10, 8), isFalse);
    expect(detector.update(10, 8), isFalse);
    expect(detector.update(10, 8), isTrue);
  });
}
