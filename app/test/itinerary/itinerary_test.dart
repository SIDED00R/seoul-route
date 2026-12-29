import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/itinerary/route_label.dart';

const _walkLeg = <String, dynamic>{
  'mode': 'WALK',
  'duration_seconds': 120,
  'distance_meters': 150,
  'from_latitude': 37.55,
  'from_longitude': 126.97,
  'to_latitude': 37.551,
  'to_longitude': 126.971,
};

void main() {
  _registerItineraryFieldTests();
  _registerReasonTests();
  _registerTransitLegTests();
  _registerWalkLegTests();
  _registerBikeCountTests();
}

void _registerItineraryFieldTests() {
  test('PlanResult fromJson with an itinerary reads every itinerary field', () {
    final result = PlanResult.fromJson({
      'itineraries': [
        {
          'start': '2026-09-29T14:02:00+09:00',
          'end': '2026-09-29T14:32:30+09:00',
          'duration_seconds': 1830,
          'transfers': 1,
          'walk_distance_meters': 512.3,
          'realtime': true,
          'realtime_delta_seconds': -60,
          'depart_in_seconds': 90,
          'crossing_wait_seconds': 45.5,
          'replanned': true,
          'labels': ['fastest', 'least_walking', 'later_added'],
          'legs': [_walkLeg],
        },
      ],
    });

    final itinerary = result.itineraries.single;
    expect(itinerary.start, '2026-09-29T14:02:00+09:00');
    expect(itinerary.end, '2026-09-29T14:32:30+09:00');
    expect(itinerary.durationSeconds, 1830);
    expect(itinerary.transferCount, 1);
    expect(itinerary.walkDistanceMeters, 512.3);
    expect(itinerary.realtime, isTrue);
    expect(itinerary.realtimeDeltaSeconds, -60);
    expect(itinerary.departInSeconds, 90);
    expect(itinerary.crossingWaitSeconds, 45.5);
    expect(itinerary.replanned, isTrue);
    expect(itinerary.labels, [RouteLabel.fastest, RouteLabel.leastWalking]);
    expect(itinerary.minutes, 32);
    expect(itinerary.legs.single.mode, 'WALK');
    expect(result.reason, isNull);
  });
}

void _registerReasonTests() {
  test('PlanResult fromJson with no itineraries reads the reason', () {
    final result = PlanResult.fromJson({
      'itineraries': <dynamic>[],
      'reason': '조건에 맞는 경로가 없습니다.',
    });

    expect(result.itineraries, isEmpty);
    expect(result.reason, '조건에 맞는 경로가 없습니다.');
  });
}

const _subwayLeg = <String, dynamic>{
  'mode': 'SUBWAY',
  'duration_seconds': 720,
  'distance_meters': 5000,
  'from_name': '왕십리(2호선)',
  'to_name': '을지로입구',
  'from_latitude': 37.561,
  'from_longitude': 127.037,
  'to_latitude': 37.566,
  'to_longitude': 126.982,
  'route': '2호선',
  'transit_leg': true,
  'polyline': '_p~iF~ps|U',
  'start': '2026-09-29T14:05:00+09:00',
  'end': '2026-09-29T14:17:00+09:00',
  'previous_departures': ['2026-09-29T14:01:00+09:00'],
  'next_departures': ['2026-09-29T14:09:00+09:00'],
  'headway_seconds': 240,
  'realtime_arrivals_seconds': [95, 410],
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
    {
      'name': '신당',
      'latitude': 37.5657,
      'longitude': 127.0196,
      'offset_seconds': 180,
    },
  ],
  'next_stop': '신당',
  'platform': '1',
  'later_stops': [
    {
      'name': '시청',
      'latitude': 37.5637,
      'longitude': 126.977,
      'offset_seconds': 840,
    },
  ],
  'stay_via': 1,
  'stay_seconds': 600,
};

void _registerTransitLegTests() {
  test('Leg fromJson with a subway leg reads every transit field', () {
    final leg = Leg.fromJson(_subwayLeg);

    expect(leg.mode, 'SUBWAY');
    expect(leg.durationSeconds, 720);
    expect(leg.distanceMeters, 5000);
    expect(leg.fromName, '왕십리(2호선)');
    expect(leg.toName, '을지로입구');
    expect(leg.fromLatitude, 37.561);
    expect(leg.fromLongitude, 127.037);
    expect(leg.toLatitude, 37.566);
    expect(leg.toLongitude, 126.982);
    expect(leg.route, '2호선');
    expect(leg.transitLeg, isTrue);
    expect(leg.polyline, '_p~iF~ps|U');
    expect(leg.start, '2026-09-29T14:05:00+09:00');
    expect(leg.end, '2026-09-29T14:17:00+09:00');
    expect(leg.previousDepartures, ['2026-09-29T14:01:00+09:00']);
    expect(leg.nextDepartures, ['2026-09-29T14:09:00+09:00']);
    expect(leg.headwaySeconds, 240);
    expect(leg.realtimeArrivalsSeconds, [95, 410]);
    expect(leg.color, '00A84D');
    expect(leg.textColor, 'FFFFFF');
    expect(leg.fastExit.single.name, '계단');
    expect(leg.fastExit.single.doors, ['2-4', '4-3']);
    expect(leg.headsign, '외선순환');
    expect(leg.stops.single.name, '신당');
    expect(leg.stops.single.latitude, 37.5657);
    expect(leg.stops.single.longitude, 127.0196);
    expect(leg.stops.single.offsetSeconds, 180);
    expect(leg.nextStop, '신당');
    expect(leg.platform, '1');
    expect(leg.laterStops.single.name, '시청');
    expect(leg.laterStops.single.latitude, 37.5637);
    expect(leg.laterStops.single.longitude, 126.977);
    expect(leg.laterStops.single.offsetSeconds, 840);
    expect(leg.stayVia, 1);
    expect(leg.staySeconds, 600);
  });
}

void _registerWalkLegTests() {
  test('Leg fromJson with a walk leg reads steps and crossings', () {
    final leg = Leg.fromJson({
      ..._walkLeg,
      'crossings': 2,
      'crossing_wait_seconds': 70.5,
      'in_station': true,
      'steps': [
        {
          'direction': 'RIGHT',
          'street': '테헤란로',
          'distance_meters': 46,
          'latitude': 37.501,
          'longitude': 127.0,
          'exit': '3',
          'entrance': '강남 8번 출구',
          'crosswalk': true,
        },
      ],
    });

    expect(leg.crossingCount, 2);
    expect(leg.crossingWaitSeconds, 70.5);
    expect(leg.inStation, isTrue);
    expect(leg.steps.single.crosswalk, isTrue);
    expect(leg.steps.single.direction, 'RIGHT');
    expect(leg.steps.single.street, '테헤란로');
    expect(leg.steps.single.distanceMeters, 46);
    expect(leg.steps.single.latitude, 37.501);
    expect(leg.steps.single.longitude, 127.0);
    expect(leg.steps.single.exit, '3');
    expect(leg.steps.single.entrance, '강남 8번 출구');
  });
}

void _registerBikeCountTests() {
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
