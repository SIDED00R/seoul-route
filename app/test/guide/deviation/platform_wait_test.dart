import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/deviation/nearby_station.dart';
import 'package:seoul_route/guide/deviation/platform_wait.dart';

const _groundHpa = 1015.0;

NearbyStation _makeStation(
  List<double> depthsMeters, {
  bool unknownUnderground = false,
  bool unknownSurface = false,
}) => NearbyStation(
  name: '가역',
  position: const LatLng(37.5, 127.0),
  platformDepthsMeters: depthsMeters,
  unknownUnderground: unknownUnderground,
  unknownSurface: unknownSurface,
);

/// 지상 기압이 _groundHpa 인 곳에서 depthMeters 아래에 seconds 초 있는다. 1초마다 기압을, 5초마다 위치를 넣는다.
class _Visit {
  final detector = PlatformWaitDetector(groundHpa: _groundHpa);
  DateTime at = DateTime(2026, 12, 29, 9);
  double _walkedMeters = 0;

  void stay(int seconds, double depthMeters, {double metersPerSecond = 0}) {
    for (var i = 1; i <= seconds; i++) {
      at = at.add(const Duration(seconds: 1));
      _walkedMeters += metersPerSecond;
      detector.observePressure(_groundHpa + depthMeters / 8.3, at);
      if (i % 5 == 0) {
        final here = LatLng(37.5 + _walkedMeters / 111320, 127.0);
        detector.observePosition(here, 20, at);
      }
    }
  }

  bool isWaiting(NearbyStation station, {bool canStand = true}) =>
      detector.isWaiting(station, at, canStand: canStand);

  bool isWaitingAbove(NearbyStation station) =>
      detector.isWaitingAbove(station, at);
}

void main() {
  _registerDeepPlatformTests();
  _registerUnknownPlatformTests();
  _registerShallowPlatformTests();
  _registerElevatedPlatformTests();
}

void _registerElevatedPlatformTests() {
  test('PlatformWaitDetector standing a minute at the height of an elevated '
      'platform waits above', () {
    final visit = _Visit()..stay(61, -12);
    expect(visit.isWaitingAbove(_makeStation([-14])), isTrue);
  });

  test('PlatformWaitDetector walking a minute at the height of an elevated '
      'platform does not wait above', () {
    final visit = _Visit()..stay(61, -14, metersPerSecond: 1);
    expect(visit.isWaitingAbove(_makeStation([-14])), isFalse);
  });

  test('PlatformWaitDetector standing a minute on a footbridge below an '
      'elevated platform does not wait above', () {
    final visit = _Visit()..stay(61, -6);
    expect(visit.isWaitingAbove(_makeStation([-14])), isFalse);
  });

  test('PlatformWaitDetector standing a minute on the street by a platform '
      'barely above it does not wait above', () {
    final visit = _Visit()..stay(61, -1);
    expect(visit.isWaitingAbove(_makeStation([-3])), isFalse);
  });

  test('PlatformWaitDetector mayBeElevated with an underground platform of '
      'unknown depth is false', () {
    final station = _makeStation([18], unknownUnderground: true);
    expect(PlatformWaitDetector.mayBeElevated(station), isFalse);
  });

  test('PlatformWaitDetector mayBeElevated with a surface platform of unknown '
      'height is true', () {
    final station = _makeStation([18], unknownSurface: true);
    expect(PlatformWaitDetector.mayBeElevated(station), isTrue);
  });
}

void _registerDeepPlatformTests() {
  test('PlatformWaitDetector 20 s near a deep platform waits even while '
      'walking along it', () {
    final visit = _Visit()..stay(21, 20.5, metersPerSecond: 1.2);
    expect(visit.isWaiting(_makeStation([18])), isTrue);
  });

  test('PlatformWaitDetector 10 s near a deep platform does not wait', () {
    final visit = _Visit()..stay(10, 18);
    expect(visit.isWaiting(_makeStation([18])), isFalse);
  });

  test('PlatformWaitDetector on the stairs to a deep platform a moment ago '
      'does not wait', () {
    final visit = _Visit()
      ..stay(30, 12)
      ..stay(15, 18);
    expect(visit.isWaiting(_makeStation([18])), isFalse);
  });

  test('PlatformWaitDetector standing in an arcade above a deep platform does '
      'not wait', () {
    final visit = _Visit()..stay(120, 6);
    expect(visit.isWaiting(_makeStation([18])), isFalse);
  });

  test('PlatformWaitDetector 20 s in a passage a little above a platform does '
      'not wait', () {
    final visit = _Visit()..stay(21, 8.5, metersPerSecond: 1.2);
    expect(visit.isWaiting(_makeStation([10])), isFalse);
  });

  test('PlatformWaitDetector 20 s at the depth of a platform just below the '
      'passages waits', () {
    final visit = _Visit()..stay(21, 9.5, metersPerSecond: 1.2);
    expect(visit.isWaiting(_makeStation([10])), isTrue);
  });
}

void _registerUnknownPlatformTests() {
  test('PlatformWaitDetector standing a minute with an unknown platform '
      'waits', () {
    final visit = _Visit()..stay(61, 9);
    final station = _makeStation([18], unknownUnderground: true);
    expect(visit.isWaiting(station), isTrue);
  });

  test('PlatformWaitDetector standing a minute in an arcade by a station with '
      'only surface platforms does not wait', () {
    final visit = _Visit()..stay(61, 9);
    final station = _makeStation([], unknownSurface: true);
    expect(visit.isWaiting(station), isFalse);
  });

  test('PlatformWaitDetector standing half a minute with an unknown platform '
      'does not wait', () {
    final visit = _Visit()..stay(35, 9);
    final station = _makeStation([], unknownUnderground: true);
    expect(visit.isWaiting(station), isFalse);
  });

  test('PlatformWaitDetector walking a minute with an unknown platform does '
      'not wait', () {
    final visit = _Visit()..stay(61, 9, metersPerSecond: 1);
    final station = _makeStation([], unknownUnderground: true);
    expect(visit.isWaiting(station), isFalse);
  });

  test('PlatformWaitDetector standing a minute where standing does not count '
      'does not wait', () {
    final visit = _Visit()..stay(61, 9);
    final station = _makeStation([], unknownUnderground: true);
    expect(visit.isWaiting(station, canStand: false), isFalse);
  });
}

void _registerShallowPlatformTests() {
  test('PlatformWaitDetector passing 20 s at the depth of a shallow platform '
      'does not wait', () {
    final visit = _Visit()..stay(21, 7, metersPerSecond: 1.2);
    expect(visit.isWaiting(_makeStation([7])), isFalse);
  });

  test('PlatformWaitDetector standing a minute at the depth of a shallow '
      'platform waits', () {
    final visit = _Visit()..stay(61, 7);
    expect(visit.isWaiting(_makeStation([7])), isTrue);
  });
}
