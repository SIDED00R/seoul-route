import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/off_route.dart';

void main() {
  _registerCountTests();
  _registerRepeatTests();
}

void _registerCountTests() {
  test('OffRouteDetector update with five consecutive samples 60m away '
      'returns true once on the fifth', () {
    final detector = OffRouteDetector();
    expect(detector.update(60, 50), isFalse);
    expect(detector.update(60, 50), isFalse);
    expect(detector.update(60, 50), isFalse);
    expect(detector.update(60, 50), isFalse);
    expect(detector.update(60, 50), isTrue);
    expect(detector.update(60, 50), isFalse);
  });

  test('OffRouteDetector update with a sample back within 60m '
      'restarts the count', () {
    final detector = OffRouteDetector(hits: 2);
    detector.update(80, 10);
    expect(detector.update(59, 10), isFalse);
    expect(detector.update(80, 10), isFalse);
    expect(detector.update(80, 10), isTrue);
  });

  test('OffRouteDetector update with accuracy over 50m '
      'neither counts nor resets', () {
    final detector = OffRouteDetector(hits: 2);
    detector.update(80, 10);
    expect(detector.update(80, 51), isFalse);
    expect(detector.update(10, 51), isFalse);
    expect(detector.update(80, 10), isTrue);
  });
}

void _registerRepeatTests() {
  test('OffRouteDetector update leaving again after a return '
      'returns true again', () {
    final detector = OffRouteDetector(hits: 2);
    detector.update(80, 10);
    expect(detector.update(80, 10), isTrue);
    detector.update(5, 10);
    detector.update(80, 10);
    expect(detector.update(80, 10), isTrue);
  });

  test('OffRouteDetector reset after detection allows detection again', () {
    final detector = OffRouteDetector(hits: 2);
    detector.update(80, 10);
    expect(detector.update(80, 10), isTrue);
    detector.reset();
    detector.update(80, 10);
    expect(detector.update(80, 10), isTrue);
  });
}
