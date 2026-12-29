import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/deviation/missed_stop.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/itinerary/leg_detail.dart';

Leg _makeRideLeg(String fromName, List<String> stops, String toName) => Leg(
  mode: 'SUBWAY',
  route: '1호선',
  transitLeg: true,
  rentedBike: false,
  start: '',
  end: '',
  durationSeconds: 0,
  distanceMeters: 0,
  fromName: fromName,
  fromLatitude: 0,
  fromLongitude: 0,
  toName: toName,
  toLatitude: 0,
  toLongitude: 0,
  polyline: '',
  stops: _makeStops(stops),
);

List<TransitStop> _makeStops(List<String> names) => [
  for (final name in names) TransitStop(name: name, latitude: 0, longitude: 0),
];

/// 가산디지털단지에서 내리지 못한 열차가 독산 다음으로 금천구청·석수·관악에 선다.
final _missed = MissedStop(
  leg: _makeRideLeg('신도림', ['구로'], '가산디지털단지'),
  next: const TransitStop(name: '독산', latitude: 0, longitude: 0),
  following: _makeStops(['금천구청', '석수', '관악']),
);

void main() {
  test('MissedStop staysOnTrain when the train stops at every station '
      'of the leg is true', () {
    expect(_missed.staysOnTrain(_makeRideLeg('독산', ['금천구청'], '석수')), isTrue);
  });

  test('MissedStop staysOnTrain when the line branches off after the first '
      'station is false', () {
    expect(_missed.staysOnTrain(_makeRideLeg('독산', ['금천구청'], '광명')), isFalse);
  });

  test('MissedStop staysOnTrain when the train ends before the destination '
      'is false', () {
    final leg = _makeRideLeg('독산', ['금천구청', '석수', '관악'], '안양');
    expect(_missed.staysOnTrain(leg), isFalse);
  });
}
