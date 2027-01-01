import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/guide/progress/boarding_wait.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

final _departure = DateTime.utc(2026, 9, 15, 5);

/// 탑승역에서 북쪽으로 meters 떨어진 곳.
LatLng _makePointNorth(double meters) => LatLng(37 + meters / 111195, 127);

final _leg = _makeLeg('SUBWAY');

Leg _makeLeg(String mode) => Leg(
  mode: mode,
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

/// 계획한 출발 3분 전에 지하철 구간에 들어온다.
BoardingWait _enterOnTime({bool riding = false, bool mustArrive = false}) =>
    BoardingWait()..enter(
      _leg,
      riding: riding,
      at: _makeTimeAfter(-180),
      mustArrive: mustArrive,
    );

void main() {
  _registerUpdateTests();
  _registerTickTests();
  _registerChooseRideTests();
  _registerLateArrivalTests();
  _registerLateEntryTests();
  _registerLeftRideTests();
  _registerJumpedFixTests();
}

void _registerUpdateTests() {
  test('BoardingWait update away from the station ends waiting', () {
    final wait = _enterOnTime();
    wait.update(_makePointNorth(300), 60, _makeTimeAfter(0));
    expect(wait.waiting, isTrue);
    wait.update(_makePointNorth(400), 60, _makeTimeAfter(10));
    expect(wait.waiting, isFalse);
  });

  test('BoardingWait update back at the station after a jumped fix waits '
      'again', () {
    final wait = _enterOnTime();
    wait.update(_makePointNorth(1300), 20, _makeTimeAfter(0));
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(2));
    expect(wait.waiting, isTrue);
  });

  test('BoardingWait update passing the boarding station on the train does not '
      'wait', () {
    final wait = _enterOnTime(riding: true, mustArrive: true);
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(0));
    expect(wait.waiting, isFalse);
  });

  // 내릴 역을 지나쳐 다음 역까지 타고 가는 동안은 탑승역 밖이지만 아직 갈아타지 않았다.
  test('BoardingWait update before arriving at the station keeps waiting', () {
    final wait = _enterOnTime(mustArrive: true);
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
    final wait = _enterOnTime();
    wait.tick(_makeTimeAfter(150), shift);
    expect(wait.waiting, isTrue);
    wait.tick(_makeTimeAfter(151), shift);
    expect(wait.waiting, isFalse);
  });

  test('BoardingWait tick with a recent fix at the station keeps waiting', () {
    final wait = _enterOnTime();
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(190));
    wait.tick(_makeTimeAfter(200), Duration.zero);
    expect(wait.waiting, isTrue);
  });
}

void _registerChooseRideTests() {
  test('BoardingWait chooseRide with a train leaving before the platform is '
      'reached picks the next one', () {
    final wait = _enterOnTime();
    final rideAt = wait.chooseRide([
      _makeTimeAfter(-90),
      _makeTimeAfter(240),
    ], _makeTimeAfter(-180));
    expect(rideAt, _makeTimeAfter(240));
  });

  // 열차가 들어오면 목록에서 사라진다. 그때 다음 열차로 바꾸면 이미 탄 사람을 계속 기다리는 중으로 본다.
  test('BoardingWait chooseRide after the chosen train came keeps its '
      'time', () {
    final wait = _enterOnTime();
    wait.chooseRide([_makeTimeAfter(120)], _makeTimeAfter(0));
    final rideAt = wait.chooseRide([_makeTimeAfter(420)], _makeTimeAfter(150));
    expect(rideAt, _makeTimeAfter(120));
  });

  test('BoardingWait chooseRide still waiting after the chosen train left '
      'picks the next one', () {
    final wait = _enterOnTime();
    wait.chooseRide([_makeTimeAfter(120)], _makeTimeAfter(0));
    final rideAt = wait.chooseRide([_makeTimeAfter(420)], _makeTimeAfter(181));
    expect(rideAt, _makeTimeAfter(420));
  });

  test('BoardingWait chooseRide with the coming train delayed by two minutes '
      'follows it', () {
    final wait = _enterOnTime();
    wait.chooseRide([_makeTimeAfter(240)], _makeTimeAfter(0));
    final rideAt = wait.chooseRide([_makeTimeAfter(360)], _makeTimeAfter(60));
    expect(rideAt, _makeTimeAfter(360));
  });
}

void _registerLateArrivalTests() {
  test('BoardingWait chooseRide reaching the station after the first train '
      'left picks the coming one', () {
    final wait = _enterOnTime();
    wait.chooseRide([_makeTimeAfter(0)], _makeTimeAfter(-180));
    wait.update(_makePointNorth(-420), 10, _makeTimeAfter(-170));
    wait.update(_makePointNorth(0), 10, _makeTimeAfter(240));
    final rideAt = wait.chooseRide([_makeTimeAfter(600)], _makeTimeAfter(241));
    expect(rideAt, _makeTimeAfter(600));
  });

  test('BoardingWait chooseRide while walking to the station keeps the coming '
      'train', () {
    final wait = _enterOnTime();
    wait.chooseRide([_makeTimeAfter(240)], _makeTimeAfter(-180));
    wait.update(_makePointNorth(-600), 20, _makeTimeAfter(-170));
    wait.update(_makePointNorth(-450), 20, _makeTimeAfter(-70));
    wait.update(_makePointNorth(-300), 20, _makeTimeAfter(30));
    expect(wait.chooseRide([], _makeTimeAfter(30)), _makeTimeAfter(240));
    wait.update(_makePointNorth(-100), 20, _makeTimeAfter(160));
    expect(wait.chooseRide([], _makeTimeAfter(160)), _makeTimeAfter(240));
  });
}

void _registerLateEntryTests() {
  // shift 는 시간표로 고른 다음 열차 기준이라, 모든 열차가 늦는 날에는 그보다 먼저 오는 열차를 탄다.
  test('BoardingWait chooseRide entered late picks the delayed train before '
      'the scheduled next one', () {
    final wait = BoardingWait()
      ..enter(
        _leg,
        riding: false,
        at: _makeTimeAfter(30),
        shift: const Duration(minutes: 10),
      );
    final rideAt = wait.chooseRide([
      _makeTimeAfter(180),
      _makeTimeAfter(780),
    ], _makeTimeAfter(31));
    expect(rideAt, _makeTimeAfter(180));
  });

  // 버스는 시간표의 다음 차가 없어 shift 가 들어온 시각까지다. at 은 그 뒤에 읽어 조금 더 늦다.
  test('BoardingWait chooseRide at a bus stop reached late picks the coming '
      'bus at once', () {
    final wait = BoardingWait()
      ..enter(
        _makeLeg('BUS'),
        riding: false,
        at: _makeTimeAfter(61),
        shift: const Duration(minutes: 1),
      );
    final rideAt = wait.chooseRide([_makeTimeAfter(540)], _makeTimeAfter(62));
    expect(rideAt, _makeTimeAfter(540));
  });
}

void _registerLeftRideTests() {
  // 탄 버스가 정류장 앞 신호에 서 있는 동안 다음 버스를 고른다. 떠난 뒤에도 남으면 도착 예정이 한 배차 늦다.
  test('BoardingWait chooseRide after leaving is not later than the first fix '
      'away', () {
    final wait = _enterOnTime();
    wait.chooseRide([_makeTimeAfter(0)], _makeTimeAfter(-180));
    wait.update(_makePointNorth(70), 10, _makeTimeAfter(70));
    wait.chooseRide([_makeTimeAfter(720)], _makeTimeAfter(70));
    wait.update(_makePointNorth(400), 10, _makeTimeAfter(100));
    wait.update(_makePointNorth(550), 10, _makeTimeAfter(110));
    final rideAt = wait.chooseRide([], _makeTimeAfter(110));
    expect(rideAt, _makeTimeAfter(100));
  });

  // 지하에서 위치가 잡힐 때 지난 역 자리가 다시 찍힌다.
  test('BoardingWait chooseRide with the boarding station sampled again on the '
      'train keeps the ride', () {
    final wait = _enterOnTime();
    wait.chooseRide([_makeTimeAfter(0)], _makeTimeAfter(-180));
    wait.tick(_makeTimeAfter(31), Duration.zero);
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(150));
    final rideAt = wait.chooseRide([_makeTimeAfter(600)], _makeTimeAfter(160));
    expect(rideAt, _makeTimeAfter(0));
  });
}

void _registerJumpedFixTests() {
  // 지난 역 자리로 튄 표본이 이어진 뒤 위치가 끊기고, 늦게 온 열차로 떠난 뒤 더 먼 자리에서 돌아온다.
  test('BoardingWait chooseRide after fixes jumped to one place keeps the late '
      'train', () {
    final wait = _enterOnTime();
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(-170));
    wait.chooseRide([_makeTimeAfter(240)], _makeTimeAfter(-170));
    wait.update(_makePointNorth(-1000), 20, _makeTimeAfter(-160));
    wait.update(_makePointNorth(-1000), 20, _makeTimeAfter(-158));
    expect(wait.chooseRide([], _makeTimeAfter(-150)), _makeTimeAfter(240));
    wait.update(_makePointNorth(1200), 20, _makeTimeAfter(300));
    expect(wait.chooseRide([], _makeTimeAfter(300)), _makeTimeAfter(240));
  });

  test('BoardingWait chooseRide on a late train first seen nearer than the '
      'jumped fix keeps the train time', () {
    final wait = _enterOnTime();
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(-170));
    wait.chooseRide([_makeTimeAfter(240)], _makeTimeAfter(-170));
    wait.update(_makePointNorth(-1000), 20, _makeTimeAfter(-160));
    wait.update(_makePointNorth(600), 20, _makeTimeAfter(280));
    wait.update(_makePointNorth(1150), 20, _makeTimeAfter(295));
    expect(wait.chooseRide([], _makeTimeAfter(295)), _makeTimeAfter(240));
  });

  test('BoardingWait chooseRide on a late train after fixes jumped further and '
      'came back keeps the train time', () {
    final wait = _enterOnTime();
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(-170));
    wait.chooseRide([_makeTimeAfter(240)], _makeTimeAfter(-170));
    wait.update(_makePointNorth(900), 20, _makeTimeAfter(-160));
    wait.update(_makePointNorth(1100), 20, _makeTimeAfter(-158));
    wait.update(_makePointNorth(0), 20, _makeTimeAfter(-150));
    wait.tick(_makeTimeAfter(271), const Duration(seconds: 240));
    final rideAt = wait.chooseRide([], _makeTimeAfter(271));
    expect(rideAt, _makeTimeAfter(240));
  });
}
