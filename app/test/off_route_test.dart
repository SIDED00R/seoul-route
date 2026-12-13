import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/off_route.dart';

void main() {
  test('OffRouteDetector update with five consecutive samples 60m away '
      'returns true once on the fifth', () {
    final d = OffRouteDetector();
    expect(d.update(60, 50), isFalse);
    expect(d.update(60, 50), isFalse);
    expect(d.update(60, 50), isFalse);
    expect(d.update(60, 50), isFalse);
    expect(d.update(60, 50), isTrue);
    expect(d.update(60, 50), isFalse);
  });

  test('OffRouteDetector update with a sample back within 60m '
      'restarts the count', () {
    final d = OffRouteDetector(hits: 2);
    d.update(80, 10);
    expect(d.update(59, 10), isFalse);
    expect(d.update(80, 10), isFalse);
    expect(d.update(80, 10), isTrue);
  });

  test('OffRouteDetector update with accuracy over 50m '
      'neither counts nor resets', () {
    final d = OffRouteDetector(hits: 2);
    d.update(80, 10);
    expect(d.update(80, 51), isFalse);
    expect(d.update(10, 51), isFalse);
    expect(d.update(80, 10), isTrue);
  });

  test('OffRouteDetector update leaving again after a return '
      'returns true again', () {
    final d = OffRouteDetector(hits: 2);
    d.update(80, 10);
    expect(d.update(80, 10), isTrue);
    d.update(5, 10);
    d.update(80, 10);
    expect(d.update(80, 10), isTrue);
  });

  test('OffRouteDetector reset after detection allows detection again', () {
    final d = OffRouteDetector(hits: 2);
    d.update(80, 10);
    expect(d.update(80, 10), isTrue);
    d.reset();
    d.update(80, 10);
    expect(d.update(80, 10), isTrue);
  });
}
