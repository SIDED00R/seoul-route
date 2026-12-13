import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/models/itinerary.dart';

const _walkLeg = <String, dynamic>{
  'mode': 'WALK',
  'duration_sec': 120,
  'distance_m': 150,
  'from_lat': 37.55,
  'from_lon': 126.97,
  'to_lat': 37.551,
  'to_lon': 126.971,
};

void main() {
  test('PlanResult fromJson with an itinerary reads every itinerary field', () {
    final result = PlanResult.fromJson({
      'itineraries': [
        {
          'start': '2026-09-29T14:02:00+09:00',
          'end': '2026-09-29T14:32:30+09:00',
          'duration_sec': 1830,
          'transfers': 1,
          'walk_distance_m': 512.3,
          'realtime': true,
          'realtime_delta_sec': -60,
          'depart_in_sec': 90,
          'crossing_wait_sec': 45.5,
          'replanned': true,
          'legs': [_walkLeg],
        },
      ],
      'note': 'n',
    });

    final itinerary = result.itineraries.single;
    expect(itinerary.start, '2026-09-29T14:02:00+09:00');
    expect(itinerary.end, '2026-09-29T14:32:30+09:00');
    expect(itinerary.durationSec, 1830);
    expect(itinerary.transfers, 1);
    expect(itinerary.walkM, 512.3);
    expect(itinerary.realtime, isTrue);
    expect(itinerary.realtimeDeltaSec, -60);
    expect(itinerary.departInSec, 90);
    expect(itinerary.crossingWaitSec, 45.5);
    expect(itinerary.replanned, isTrue);
    expect(itinerary.minutes, 32);
    expect(itinerary.legs.single.mode, 'WALK');
    expect(result.note, 'n');
    expect(result.reason, isNull);
  });

  test('PlanResult fromJson with no itineraries reads the reason', () {
    final result = PlanResult.fromJson({
      'itineraries': <dynamic>[],
      'reason': '경로 없음: 구간 1',
    });

    expect(result.itineraries, isEmpty);
    expect(result.reason, '경로 없음: 구간 1');
  });

  test('Leg fromJson with a subway leg reads every transit field', () {
    final leg = Leg.fromJson({
      'mode': 'SUBWAY',
      'duration_sec': 720,
      'distance_m': 5000,
      'from_name': '왕십리(2호선)',
      'to_name': '을지로입구',
      'from_lat': 37.561,
      'from_lon': 127.037,
      'to_lat': 37.566,
      'to_lon': 126.982,
      'route': '2호선',
      'transit_leg': true,
      'polyline': '_p~iF~ps|U',
      'start': '2026-09-29T14:05:00+09:00',
      'end': '2026-09-29T14:17:00+09:00',
      'prev_departures': ['2026-09-29T14:01:00+09:00'],
      'next_departures': ['2026-09-29T14:09:00+09:00'],
      'headway_sec': 240,
      'realtime_arrivals_sec': [95, 410],
      'color': '00A84D',
      'text_color': 'FFFFFF',
      'fast_exit': [
        {
          'facility': '계단',
          'doors': ['2-4', '4-3'],
        },
      ],
      'headsign': '외선순환',
      'stops': [
        {'name': '신당', 'lat': 37.5657, 'lon': 127.0196, 'offset_sec': 180},
      ],
      'stay_via': 1,
      'stay_sec': 600,
    });

    expect(leg.mode, 'SUBWAY');
    expect(leg.durationSec, 720);
    expect(leg.distanceM, 5000);
    expect(leg.fromName, '왕십리(2호선)');
    expect(leg.toName, '을지로입구');
    expect(leg.fromLat, 37.561);
    expect(leg.fromLon, 127.037);
    expect(leg.toLat, 37.566);
    expect(leg.toLon, 126.982);
    expect(leg.route, '2호선');
    expect(leg.transitLeg, isTrue);
    expect(leg.polyline, '_p~iF~ps|U');
    expect(leg.start, '2026-09-29T14:05:00+09:00');
    expect(leg.end, '2026-09-29T14:17:00+09:00');
    expect(leg.prevDepartures, ['2026-09-29T14:01:00+09:00']);
    expect(leg.nextDepartures, ['2026-09-29T14:09:00+09:00']);
    expect(leg.headwaySec, 240);
    expect(leg.realtimeArrivalsSec, [95, 410]);
    expect(leg.color, '00A84D');
    expect(leg.textColor, 'FFFFFF');
    expect(leg.fastExit.single.name, '계단');
    expect(leg.fastExit.single.doors, ['2-4', '4-3']);
    expect(leg.headsign, '외선순환');
    expect(leg.stops.single.name, '신당');
    expect(leg.stops.single.lat, 37.5657);
    expect(leg.stops.single.lon, 127.0196);
    expect(leg.stops.single.offsetSec, 180);
    expect(leg.stayVia, 1);
    expect(leg.staySec, 600);
  });

  test('Leg fromJson with a walk leg reads steps and crossings', () {
    final leg = Leg.fromJson({
      ..._walkLeg,
      'crossings': 2,
      'crossing_wait_sec': 70.5,
      'in_station': true,
      'steps': [
        {
          'dir': 'RIGHT',
          'street': '테헤란로',
          'distance_m': 46,
          'lat': 37.501,
          'lon': 127.0,
          'exit': '3',
          'entrance': '강남 8번 출구',
        },
      ],
    });

    expect(leg.crossings, 2);
    expect(leg.crossingWaitSec, 70.5);
    expect(leg.inStation, isTrue);
    expect(leg.steps.single.dir, 'RIGHT');
    expect(leg.steps.single.street, '테헤란로');
    expect(leg.steps.single.distanceM, 46);
    expect(leg.steps.single.lat, 37.501);
    expect(leg.steps.single.lon, 127.0);
    expect(leg.steps.single.exit, '3');
    expect(leg.steps.single.entrance, '강남 8번 출구');
  });

  test('Leg fromJson with a counted empty bike station reads 0 bikes', () {
    final leg = Leg.fromJson({
      ..._walkLeg,
      'mode': 'BICYCLE',
      'rented_bike': true,
      'has_bike_count': true,
    });

    expect(leg.rentedBike, isTrue);
    expect(leg.bikesAvailable, 0);
  });

  test('Leg fromJson with a counted bike station reads the bike count', () {
    final leg = Leg.fromJson({
      ..._walkLeg,
      'mode': 'BICYCLE',
      'rented_bike': true,
      'has_bike_count': true,
      'bikes_available': 3,
    });

    expect(leg.bikesAvailable, 3);
  });

  test('Leg fromJson without a bike count reads null bikes', () {
    final leg = Leg.fromJson({
      ..._walkLeg,
      'mode': 'BICYCLE',
      'rented_bike': true,
      'bikes_available': 3,
    });

    expect(leg.bikesAvailable, isNull);
  });
}
