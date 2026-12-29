import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/sensing/building_exit_meter.dart';

/// 09:00 에 켠 안내에 1초마다 기압을 넣는다. 높이는 1층 바깥을 0 으로 한 m 이고, 8m 에 1hPa 로 바꾼다.
class _Trip {
  _Trip({required this._height, DateTime? plannedStart})
    : meter = BuildingExitMeter(plannedStart: plannedStart);

  final BuildingExitMeter meter;
  DateTime _at = DateTime(2026, 12, 28, 9);
  double _height;

  void stay({required int seconds}) =>
      move(seconds: seconds, toHeight: _height);

  void move({required int seconds, required double toHeight}) {
    final from = _height;
    for (var i = 1; i <= seconds; i++) {
      _at = _at.add(const Duration(seconds: 1));
      _height = from + (toHeight - from) * i / seconds;
      meter.observePressure(1020 - _height / 8, _at);
    }
  }
}

void main() {
  _registerPlannedStartTests();
  _registerUpperFloorTests();
  _registerDisturbanceTests();
  _registerOtherStartTests();
  _registerTimeLimitTests();
}

void _registerPlannedStartTests() {
  test('BuildingExitMeter started after the planned start returns the time '
      'since the guide started', () {
    final trip = _Trip(height: 40, plannedStart: DateTime(2026, 12, 28, 8, 58))
      ..stay(seconds: 100)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), closeTo(140, 5));
  });

  test('BuildingExitMeter waiting upstairs past the planned start returns the '
      'time since the planned start', () {
    final trip = _Trip(height: 40, plannedStart: DateTime(2026, 12, 28, 9, 20))
      ..stay(seconds: 1260)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), closeTo(100, 5));
  });

  test('BuildingExitMeter leaving before the planned start returns the time '
      'since the descent started', () {
    final trip = _Trip(height: 40, plannedStart: DateTime(2026, 12, 28, 9, 20))
      ..stay(seconds: 300)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), closeTo(40, 5));
  });

  test('BuildingExitMeter leaving a low floor before the planned start returns '
      'null', () {
    final trip = _Trip(height: 6, plannedStart: DateTime(2026, 12, 28, 9, 20))
      ..stay(seconds: 300)
      ..move(seconds: 24, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), isNull);
  });
}

void _registerUpperFloorTests() {
  test('BuildingExitMeter with an elevator that stops and goes back up '
      'returns the time to reach the ground', () {
    final trip = _Trip(height: 40)
      ..stay(seconds: 60)
      ..move(seconds: 20, toHeight: 20)
      ..stay(seconds: 30)
      ..move(seconds: 10, toHeight: 30)
      ..move(seconds: 30, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), closeTo(150, 5));
  });

  test('BuildingExitMeter back up after reaching the ground returns the first '
      'arrival', () {
    final trip = _Trip(height: 40)
      ..stay(seconds: 60)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 10)
      ..move(seconds: 40, toHeight: 40)
      ..stay(seconds: 60)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), closeTo(100, 5));
  });
}

void _registerDisturbanceTests() {
  test('BuildingExitMeter with a one second pressure jump upstairs ignores the '
      'jump', () {
    final trip = _Trip(height: 40)
      ..stay(seconds: 30)
      ..move(seconds: 1, toHeight: 0)
      ..move(seconds: 1, toHeight: 40)
      ..stay(seconds: 68)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), closeTo(140, 5));
  });
}

void _registerOtherStartTests() {
  test('BuildingExitMeter from exactly one floor up returns null', () {
    final trip = _Trip(height: 3)
      ..stay(seconds: 60)
      ..move(seconds: 20, toHeight: 0)
      ..stay(seconds: 60);

    expect(trip.meter.measureSeconds(), isNull);
  });

  test('BuildingExitMeter up from a deep platform returns null', () {
    final trip = _Trip(height: -15)
      ..stay(seconds: 60)
      ..move(seconds: 60, toHeight: 0)
      ..stay(seconds: 60);

    expect(trip.meter.measureSeconds(), isNull);
  });
}

void _registerTimeLimitTests() {
  // 내려오기 시작해 38초 뒤 지상 2m 안에 닿고, 처음 표본은 안내를 켠 지 1초 뒤다.
  test('BuildingExitMeter reaching the ground in 15 minutes and 1 second '
      'returns null', () {
    final trip = _Trip(height: 40)
      ..stay(seconds: 864)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), isNull);
  });

  test('BuildingExitMeter reaching the ground in exactly 15 minutes returns '
      '900 seconds', () {
    final trip = _Trip(height: 40)
      ..stay(seconds: 863)
      ..move(seconds: 40, toHeight: 0)
      ..stay(seconds: 90);

    expect(trip.meter.measureSeconds(), 900);
  });
}
