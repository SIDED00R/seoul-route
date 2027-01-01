import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/progress/boarding_wait.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

final _departure = DateTime.utc(2026, 9, 15, 5);

/// 탑승역에서 북쪽으로 meters 떨어진 곳.
LatLng _makePointNorth(double meters) => LatLng(37 + meters / 111195, 127);

final _leg = Leg(
  mode: 'SUBWAY',
  route: '1호선',
  transitLeg: true,
  rentedBike: false,
  start: _departure.toIso8601String(),
  end: _departure.add(const Duration(minutes: 5)).toIso8601String(),
  durationSeconds: 300,
  distanceMeters: 5500,
  fromName: '가',
  fromLatitude: 37,
  fromLongitude: 127,
  toName: '나',
  toLatitude: 37.05,
  toLongitude: 127,
  polyline: '',
);

DateTime _makeTimeAfter(int seconds) =>
    _departure.add(Duration(seconds: seconds));

void main() {
  _registerUpdateTests();
  _registerTickTests();
  _registerChooseRideTests();
}

void _registerUpdateTests() {
  test('BoardingWait update away from the station ends waiting', () {
    final wait = BoardingWait()..enter(_leg, riding: false);
    wait.update(_makePointNorth(300), 60, _makeTimeAfter(0));
    expect(wait.waiting, isTrue);
    wait.update(_makePointNorth(400), 60, _makeTimeAfter(10));
    expect(wait.waiting, isFalse);
  });

  test('BoardingWait update back at the station after a jumped fix waits '
      'again', () {
    final wait = BoardingWait()..enter(_leg, riding: false);
    wait.update(_makePointNorth(1300), 20, _makeTimeAfter(0));
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(2));
    expect(wait.waiting, isTrue);
  });

  test('BoardingWait update passing the boarding station on the train does not '
      'wait', () {
    final wait = BoardingWait()..enter(_leg, riding: true, mustArrive: true);
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(0));
    expect(wait.waiting, isFalse);
  });

  // 내릴 역을 지나쳐 다음 역까지 타고 가는 동안은 탑승역 밖이지만 아직 갈아타지 않았다.
  test('BoardingWait update before arriving at the station keeps waiting', () {
    final wait = BoardingWait()..enter(_leg, riding: false, mustArrive: true);
    wait.update(_makePointNorth(-900), 20, _makeTimeAfter(0));
    expect(wait.waiting, isTrue);
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(60));
    wait.update(_makePointNorth(900), 20, _makeTimeAfter(120));
    expect(wait.waiting, isFalse);
  });
}

void _registerTickTests() {
  test('BoardingWait tick without fixes ends waiting after the shifted '
      'departure', () {
    const shift = Duration(minutes: 2);
    final wait = BoardingWait()..enter(_leg, riding: false);
    wait.tick(_makeTimeAfter(150), shift);
    expect(wait.waiting, isTrue);
    wait.tick(_makeTimeAfter(151), shift);
    expect(wait.waiting, isFalse);
  });

  test('BoardingWait tick with a recent fix at the station keeps waiting', () {
    final wait = BoardingWait()..enter(_leg, riding: false);
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(190));
    wait.tick(_makeTimeAfter(200), Duration.zero);
    expect(wait.waiting, isTrue);
  });
}

void _registerChooseRideTests() {
  test('BoardingWait chooseRide with a train leaving before the platform is '
      'reached picks the next one', () {
    final wait = BoardingWait()..enter(_leg, riding: false);
    final rideAt = wait.chooseRide([
      _makeTimeAfter(-90),
      _makeTimeAfter(240),
    ], _makeTimeAfter(-180));
    expect(rideAt, _makeTimeAfter(240));
  });

  // 열차가 들어오면 목록에서 사라진다. 그때 다음 열차로 바꾸면 이미 탄 사람을 계속 기다리는 중으로 본다.
  test('BoardingWait chooseRide after the chosen train came keeps its '
      'time', () {
    final wait = BoardingWait()..enter(_leg, riding: false);
    wait.chooseRide([_makeTimeAfter(120)], _makeTimeAfter(0));
    final rideAt = wait.chooseRide([_makeTimeAfter(420)], _makeTimeAfter(150));
    expect(rideAt, _makeTimeAfter(120));
  });

  test('BoardingWait chooseRide still waiting after the chosen train left '
      'picks the next one', () {
    final wait = BoardingWait()..enter(_leg, riding: false);
    wait.chooseRide([_makeTimeAfter(120)], _makeTimeAfter(0));
    final rideAt = wait.chooseRide([_makeTimeAfter(420)], _makeTimeAfter(181));
    expect(rideAt, _makeTimeAfter(420));
  });
}
