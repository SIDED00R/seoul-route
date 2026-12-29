import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/sensing/underground_detector.dart';

const _groundHpa = 1020.87;

/// _Trip 이 걷는 곳에서 먼 역.
const _farStation = LatLng(37.5, 126.97);

/// 1초마다 기압을, 2초마다 위치를 넣는다. 높이는 1층 바깥을 0 으로 한 m 이고, 8m 에 1hPa 로 바꾼다. accuracyMeters 가
/// null 이면 위치가 오지 않는다.
class _Trip {
  _Trip({this._heightMeters = 0});

  final detector = UndergroundDetector();
  DateTime _at = DateTime(2026, 12, 28, 9);
  double _heightMeters;
  double _walkedMeters = 0;

  void move({
    required int seconds,
    double toHeightMeters = 0,
    required double? accuracyMeters,
    double metersPerSecond = 1.2,
  }) {
    final fromMeters = _heightMeters;
    for (var i = 1; i <= seconds; i++) {
      _at = _at.add(const Duration(seconds: 1));
      _heightMeters = fromMeters + (toHeightMeters - fromMeters) * i / seconds;
      _walkedMeters += metersPerSecond;
      detector.observePressure(_groundHpa - _heightMeters / 8, _at);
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
  _registerStairsWithGnssTests();
  _registerForgetGroundTests();
  _registerGroundPlaceTests();
  _registerBusDownhillTests();
  _registerBuildingTests();
  _registerSlopeTests();
  _registerStartedUndergroundTests();
  _registerClimbTests();
  _registerNotClimbingTests();
}

void _registerClimbTests() {
  test('UndergroundDetector up to an elevated platform with GNSS and back down '
      'keeps the street as the ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: 14, accuracyMeters: 5);
    trip.move(seconds: 60, toHeightMeters: 14, accuracyMeters: 5);
    expect(trip.detector.climbFootHpa, closeTo(_groundHpa, 0.05));
    trip.move(seconds: 40, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.ground);
    expect(trip.detector.climbFootHpa, isNull);
    expect(trip.detector.groundHpa, closeTo(_groundHpa, 0.05));
  });

  test('UndergroundDetector down below the street from an elevated platform '
      'turns underground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: 14, accuracyMeters: 25);
    trip.move(seconds: 80, toHeightMeters: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    expect(trip.detector.climbFootHpa, isNull);
  });

  test('UndergroundDetector up the stairs with imprecise positions drifting '
      'away climbs', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(
      seconds: 40,
      toHeightMeters: 14,
      accuracyMeters: 60,
      metersPerSecond: 20,
    );
    expect(trip.detector.climbFootHpa, isNotNull);
  });
}

void _registerNotClimbingTests() {
  test('UndergroundDetector walking up a gentle slope does not climb', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 400, toHeightMeters: 20, accuracyMeters: 5);
    expect(trip.detector.climbFootHpa, isNull);
  });

  test('UndergroundDetector riding a bus up a hill does not climb', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(
      seconds: 50,
      toHeightMeters: 16,
      accuracyMeters: 5,
      metersPerSecond: 8.3,
    );
    expect(trip.detector.climbFootHpa, isNull);
  });

  test('UndergroundDetector 150 m away from the top of the stairs forgets the '
      'climb', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: 14, accuracyMeters: 25);
    trip.move(seconds: 60, toHeightMeters: 14, accuracyMeters: 25);
    expect(trip.detector.climbFootHpa, isNotNull);
    trip.move(seconds: 120, toHeightMeters: 14, accuracyMeters: 25);
    expect(trip.detector.climbFootHpa, isNull);
  });
}

void _registerUndergroundTests() {
  test('UndergroundDetector down the stairs and back outside turns underground '
      'then ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
    trip.move(seconds: 40, toHeightMeters: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 1800, toHeightMeters: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 40, accuracyMeters: 25);
    trip.move(seconds: 40, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector underground with one precise position stays '
      'underground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: -10, accuracyMeters: 25);
    trip.move(seconds: 2, toHeightMeters: -10, accuracyMeters: 6);
    trip.move(seconds: 10, toHeightMeters: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
  });

  test('UndergroundDetector one precise position after a gap without positions '
      'stays underground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: -10, accuracyMeters: null);
    trip.move(seconds: 2, toHeightMeters: -10, accuracyMeters: 6);
    expect(trip.detector.level, GroundLevel.underground);
  });
}

void _registerBackOutsideTests() {
  test('UndergroundDetector out of a lower exit with one imprecise position '
      'turns ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: -10, accuracyMeters: 25);
    trip.move(seconds: 20, toHeightMeters: -3, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 18, toHeightMeters: -3, accuracyMeters: 5);
    trip.move(seconds: 2, toHeightMeters: -3, accuracyMeters: 9);
    trip.move(seconds: 18, toHeightMeters: -3, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector out of a lower exit without GNSS is no longer '
      'below', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: -10, accuracyMeters: 25);
    expect(trip.detector.staysBelow, isTrue);
    trip.move(seconds: 20, toHeightMeters: -4, accuracyMeters: 25);
    expect(trip.detector.staysBelow, isFalse);
  });

  test('UndergroundDetector back at the ground pressure without GNSS turns '
      'ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: -10, accuracyMeters: 25);
    trip.move(seconds: 30, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.ground);
  });
}

void _registerStairsWithGnssTests() {
  // 계단을 내려가는 동안에도 정확한 위치가 이어진 실제 기록이 있다.
  test('UndergroundDetector down the stairs with GNSS coming back for 50 m '
      'stays underground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 14, toHeightMeters: -6, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 42, toHeightMeters: -10, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.underground);
  });

  test('UndergroundDetector walking 100 m with GNSS after a false underground '
      'turns ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 30, toHeightMeters: -6, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 100, toHeightMeters: -6, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });
}

void _registerForgetGroundTests() {
  test('UndergroundDetector after a train ride does not compare with the '
      'ground before it', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.detector.forgetGround(alightedAt: _farStation);
    trip.move(seconds: 40, toHeightMeters: -10, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.unknown);
    expect(trip.detector.groundHpa, isNull);
  });

  test('UndergroundDetector alighting on a deep platform compares with the '
      'ground of that station', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 40, toHeightMeters: -15, accuracyMeters: 25);
    trip.detector.forgetGround(alightedAt: _farStation);
    expect(trip.detector.needsStationGround, isTrue);
    expect(trip.detector.staysBelow, isFalse);
    trip.detector.stationGroundHpa = _groundHpa;
    trip.move(seconds: 2, toHeightMeters: -15, accuracyMeters: 25);
    expect(trip.detector.staysBelow, isTrue);
  });
}

void _registerGroundPlaceTests() {
  test('UndergroundDetector down from the elevated platform of the alighted '
      'station stays ground', () {
    final trip = _Trip(heightMeters: 15);
    trip.detector.forgetGround(alightedAt: const LatLng(37.55, 126.97));
    trip.move(seconds: 60, toHeightMeters: 15, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
    expect(trip.detector.groundHpa, isNull);
    trip.move(seconds: 40, accuracyMeters: 15);
    expect(trip.detector.level, GroundLevel.ground);
    trip.move(seconds: 60, accuracyMeters: 5);
    expect(trip.detector.groundHpa, _groundHpa);
  });

  test('UndergroundDetector 700 m from where the ground was measured forgets '
      'it', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 60, accuracyMeters: 25, metersPerSecond: 10);
    expect(trip.detector.groundHpa, isNotNull);
    trip.move(seconds: 20, accuracyMeters: 25, metersPerSecond: 10);
    expect(trip.detector.groundHpa, isNull);
  });
}

void _registerBusDownhillTests() {
  void rideDownhill(_Trip trip) => trip.move(
    seconds: 300,
    toHeightMeters: -15,
    accuracyMeters: 25,
    metersPerSecond: 10,
  );

  test('UndergroundDetector riding a bus down a gentle slope after starting '
      'near a station stays ground', () {
    final trip = _Trip()..detector.stationGroundHpa = _groundHpa;
    trip.move(seconds: 40, accuracyMeters: 5);
    rideDownhill(trip);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector riding a bus down a gentle slope from the alighted '
      'station stays ground', () {
    final trip = _Trip();
    trip.detector
      ..forgetGround(alightedAt: const LatLng(37.55, 126.97))
      ..stationGroundHpa = _groundHpa;
    trip.move(seconds: 60, accuracyMeters: 5);
    rideDownhill(trip);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector back down into the alighted station after a short '
      'walk outside turns underground', () {
    final trip = _Trip();
    trip.detector
      ..forgetGround(alightedAt: const LatLng(37.55, 126.97))
      ..stationGroundHpa = _groundHpa;
    trip.move(seconds: 50, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
    trip.move(seconds: 40, toHeightMeters: -14, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
  });
}

void _registerBuildingTests() {
  test('UndergroundDetector started on an upper floor with GNSS and taken down '
      'by elevator stays unknown', () {
    final trip = _Trip(heightMeters: 20)
      ..move(
        seconds: 120,
        toHeightMeters: 20,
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
    trip.move(seconds: 60, toHeightMeters: 20, accuracyMeters: 30);
    trip.move(seconds: 40, accuracyMeters: 30);
    expect(trip.detector.level, GroundLevel.ground);
  });
}

void _registerSlopeTests() {
  test('UndergroundDetector walking a gentle slope with poor GNSS stays '
      'ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 400, toHeightMeters: -20, accuracyMeters: 20);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector walking down outdoor stairs with GNSS stays '
      'ground', () {
    final trip = _Trip()..move(seconds: 40, accuracyMeters: 5);
    trip.move(seconds: 12, accuracyMeters: 25);
    trip.move(
      seconds: 40,
      toHeightMeters: -10,
      accuracyMeters: 7,
      metersPerSecond: 0.5,
    );
    expect(trip.detector.level, GroundLevel.ground);
  });
}

void _registerStartedUndergroundTests() {
  test('UndergroundDetector started on a deep platform turns underground then '
      'ground outside', () {
    final trip = _Trip(heightMeters: -15)
      ..move(seconds: 20, toHeightMeters: -15, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.unknown);
    trip.detector.stationGroundHpa = _groundHpa;
    trip.move(seconds: 2, toHeightMeters: -15, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 40, accuracyMeters: 25);
    trip.move(seconds: 40, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector started indoors far below the station ground turns '
      'ground after 30 m outside', () {
    final trip = _Trip(heightMeters: -15)
      ..detector.stationGroundHpa = _groundHpa;
    trip.move(seconds: 20, toHeightMeters: -15, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.underground);
    trip.move(seconds: 30, toHeightMeters: -15, accuracyMeters: 5);
    expect(trip.detector.level, GroundLevel.ground);
  });

  test('UndergroundDetector started indoors a little below the station ground '
      'stays unknown', () {
    final trip = _Trip(heightMeters: -5)
      ..detector.stationGroundHpa = _groundHpa;
    trip.move(seconds: 60, toHeightMeters: -5, accuracyMeters: 25);
    expect(trip.detector.level, GroundLevel.unknown);
  });
}
