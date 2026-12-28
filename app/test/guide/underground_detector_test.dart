import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/underground_detector.dart';

const _groundHpa = 1020.87;

/// 1초마다 기압을, 2초마다 위치를 넣는다. 높이는 1층 바깥을 0 으로 한 m 이고, 8m 에 1hPa 로 바꾼다. accuracyMeters 가
/// null 이면 위치가 오지 않는다.
class _Trip {
  _Trip({this._height = 0});

  final detector = UndergroundDetector();
  DateTime _at = DateTime(2026, 12, 28, 9);
  double _height;
  double _walkedMeters = 0;

  void move({
    required int seconds,
    double toHeight = 0,
    required double? accuracyMeters,
    double metersPerSecond = 1.2,
  }) {
    final from = _height;
    for (var i = 1; i <= seconds; i++) {
      _at = _at.add(const Duration(seconds: 1));
      _height = from + (toHeight - from) * i / seconds;
      _walkedMeters += metersPerSecond;
      detector.observePressure(_groundHpa - _height / 8, _at);
      if (i.isEven && accuracyMeters != null) {
        detector.observePosition(
          LatLng(37.55 + _walkedMeters / 111320, 126.97),
          accuracyMeters,
          _at,
        );
      }
    }
  }
}

void main() {
  _registerUndergroundTests();
  _registerBackOutsideTests();
  _registerBuildingTests();
  _registerSlopeTests();
  _registerStartedUndergroundTests();
}

void _registerUndergroundTests() {
  test('UndergroundDetector down the stairs and back outside turns underground '
      'then ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
    trip.move(seconds: 40, toHeight: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 1800, toHeight: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 40, accuracyMeters: 25);
    trip.move(seconds: 40, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector underground with one precise position stays '
      'underground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeight: -10, accuracyMeters: 25);
    trip.move(seconds: 2, toHeight: -10, accuracyMeters: 6);
    trip.move(seconds: 10, toHeight: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
  });

  test('UndergroundDetector one precise position after a gap without positions '
      'stays underground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeight: -10, accuracyMeters: null);
    trip.move(seconds: 2, toHeight: -10, accuracyMeters: 6);
    expect(trip.detector.level, GroundLevel.underground);
  });
}

void _registerBackOutsideTests() {
  test('UndergroundDetector back outside with one imprecise position turns '
      'ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeight: -10, accuracyMeters: 25);
    trip.move(seconds: 20, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 18, accuracyMeters: 5);
    trip.move(seconds: 2, accuracyMeters: 9);
    trip.move(seconds: 18, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });
}

void _registerBuildingTests() {
  test('UndergroundDetector started on an upper floor with GNSS and taken down '
      'by elevator stays unknown', () {
    final trip = _Trip(height: 20)
      ..move(
        seconds: 120,
        toHeight: 20,
        accuracyMeters: 7,
        metersPerSecond: 0.05,
      )
      ..move(seconds: 30, accuracyMeters: 30, metersPerSecond: 0);
    expect(trip.detector.level, GroundLevel.unknown);
    trip.move(seconds: 40, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector up a building and back to the first floor stays '
      'ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 60, toHeight: 20, accuracyMeters: 30);
    trip.move(seconds: 40, accuracyMeters: 30);
    expect(trip.detector.level, GroundLevel.ground);
  });
}

void _registerSlopeTests() {
  test('UndergroundDetector walking a gentle slope with poor GNSS stays '
      'ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 400, toHeight: -20, accuracyMeters: 20);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector walking down outdoor stairs with GNSS stays '
      'ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 12, accuracyMeters: 25);
    trip.move(
      seconds: 40,
      toHeight: -10,
      accuracyMeters: 7,
      metersPerSecond: 0.5,
    );
    expect(trip.detector.level, GroundLevel.ground);
  });
}

void _registerStartedUndergroundTests() {
  test('UndergroundDetector started on a deep platform turns underground then '
      'ground outside', () {
    final trip = _Trip(height: -15)
      ..move(seconds: 20, toHeight: -15, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.unknown);
    trip.detector.stationGroundHpa = _groundHpa;
    trip.move(seconds: 2, toHeight: -15, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 40, accuracyMeters: 25);
    trip.move(seconds: 40, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector started indoors a little below the station ground '
      'stays unknown', () {
    final trip = _Trip(height: -5)..detector.stationGroundHpa = _groundHpa;
    trip.move(seconds: 60, toHeight: -5, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.unknown);
  });
}
