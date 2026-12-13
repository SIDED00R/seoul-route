import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/models/place.dart';
import 'package:seoul_route/models/plan_request.dart';

const _a = Place(name: 'A역', address: 'a', lat: 37.55, lon: 126.97);
const _b = Place(name: 'B역', address: 'b', lat: 37.50, lon: 127.03);
const _c = Place(name: 'C역', address: 'c', lat: 37.52, lon: 126.92);

void main() {
  test('PlanRequest toJson with every option set writes the full body', () {
    final request = PlanRequest(
      origin: _a,
      destination: _b,
      via: const [_c, _a],
      segmentModes: const [SegmentMode.walk, SegmentMode.bike, SegmentMode.any],
      viaStayMinutes: const [30, 0],
      bikeLimitMinutes: 120,
      depart: DateTime.fromMillisecondsSinceEpoch(1791158400000),
    );

    expect(request.toJson(), {
      'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      'destination': {'latitude': 37.50, 'longitude': 127.03, 'name': 'B역'},
      'via': [
        {
          'latitude': 37.52,
          'longitude': 126.92,
          'name': 'C역',
          'stay_minutes': 30,
        },
        {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      ],
      'segment_modes': ['walk', 'bike', 'any'],
      'bike_limit_minutes': 120,
      'depart': '2026-10-05T00:00:00.000Z',
    });
  });

  test('PlanRequest toJson with every segment on any omits optional keys', () {
    const request = PlanRequest(
      origin: _a,
      destination: _b,
      segmentModes: [SegmentMode.any],
    );

    expect(request.toJson(), {
      'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      'destination': {'latitude': 37.50, 'longitude': 127.03, 'name': 'B역'},
    });
  });

  test('PlanRequest toJson with an arrival time writes arrive in UTC', () {
    final request = PlanRequest(
      origin: _a,
      destination: _b,
      arrive: DateTime.fromMillisecondsSinceEpoch(1791158400000),
    );

    expect(request.toJson(), {
      'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      'destination': {'latitude': 37.50, 'longitude': 127.03, 'name': 'B역'},
      'arrive': '2026-10-05T00:00:00.000Z',
    });
  });

  test('PlanRequest fromJson with a full body restores every field', () {
    final request = PlanRequest.fromJson({
      'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      'destination': {'latitude': 37.50, 'longitude': 127.03, 'name': 'B역'},
      'via': [
        {
          'latitude': 37.52,
          'longitude': 126.92,
          'name': 'C역',
          'stay_minutes': 30,
        },
        {'latitude': 37.53, 'longitude': 126.95, 'name': 'D역'},
      ],
      'segment_modes': ['walk', 'bike', 'transit'],
      'bike_limit_minutes': 120,
      'depart': '2026-10-05T00:00:00.000Z',
    });

    expect(request.origin.name, 'A역');
    expect(request.origin.lat, 37.55);
    expect(request.origin.lon, 126.97);
    expect(request.destination.name, 'B역');
    expect(request.destination.lat, 37.50);
    expect(request.destination.lon, 127.03);
    expect(request.via[0].name, 'C역');
    expect(request.via[1].name, 'D역');
    expect(request.via[1].lat, 37.53);
    expect(request.via[1].lon, 126.95);
    expect(request.segmentModes, [
      SegmentMode.walk,
      SegmentMode.bike,
      SegmentMode.transit,
    ]);
    expect(request.viaStayMinutes, [30, 0]);
    expect(request.bikeLimitMinutes, 120);
    expect(request.depart!.toUtc(), DateTime.utc(2026, 10, 5));
    expect(request.arrive, isNull);
  });

  test('PlanRequest fromJson without segment_modes fills any per segment', () {
    final request = PlanRequest.fromJson({
      'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      'destination': {'latitude': 37.50, 'longitude': 127.03, 'name': 'B역'},
      'via': [
        {'latitude': 37.52, 'longitude': 126.92, 'name': 'C역'},
      ],
      'arrive': '2026-10-05T00:00:00.000Z',
    });

    expect(request.segmentModes, [SegmentMode.any, SegmentMode.any]);
    expect(request.viaStayMinutes, [0]);
    expect(request.bikeLimitMinutes, 0);
    expect(request.depart, isNull);
    expect(request.arrive!.toUtc(), DateTime.utc(2026, 10, 5));
  });
}
