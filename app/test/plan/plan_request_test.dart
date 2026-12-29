import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/plan/plan_request.dart';

const _first = Place(
  name: 'A역',
  address: 'a',
  latitude: 37.55,
  longitude: 126.97,
);
const _second = Place(
  name: 'B역',
  address: 'b',
  latitude: 37.50,
  longitude: 127.03,
);
const _third = Place(
  name: 'C역',
  address: 'c',
  latitude: 37.52,
  longitude: 126.92,
);

void main() {
  _registerToJsonFullBodyTests();
  _registerToJsonOptionalKeyTests();
  _registerFromJsonFullBodyTests();
  _registerFromJsonDefaultTests();
  _registerBuildingTimeTests();
}

void _registerBuildingTimeTests() {
  const json = {
    'origin': {
      'latitude': 37.55,
      'longitude': 126.97,
      'name': 'A역',
      'building_seconds': 180,
    },
    'destination': {
      'latitude': 37.50,
      'longitude': 127.03,
      'name': 'B역',
      'building_seconds': 90,
    },
  };

  test('PlanRequest toJson with building times writes them on both ends', () {
    const request = PlanRequest(
      origin: _first,
      destination: _second,
      originBuildingSeconds: 180,
      destinationBuildingSeconds: 90,
    );

    expect(request.toJson(), json);
  });

  test('PlanRequest fromJson with building times restores them', () {
    final request = PlanRequest.fromJson(json);

    expect(request.originBuildingSeconds, 180);
    expect(request.destinationBuildingSeconds, 90);
  });
}

void _registerToJsonFullBodyTests() {
  test('PlanRequest toJson with every option set writes the full body', () {
    final request = PlanRequest(
      origin: _first,
      destination: _second,
      via: const [_third, _first],
      segmentModes: const [SegmentMode.walk, SegmentMode.bike, SegmentMode.any],
      viaStayMinutes: const [30, 0],
      bikeLimitMinutes: 120,
      depart: DateTime.fromMillisecondsSinceEpoch(1791158400000),
      originOnBoard: true,
    );

    expect(request.toJson(), {
      'origin': {
        'latitude': 37.55,
        'longitude': 126.97,
        'name': 'A역',
        'on_board': true,
      },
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
}

void _registerToJsonOptionalKeyTests() {
  test('PlanRequest toJson with every segment on any omits optional keys', () {
    const request = PlanRequest(
      origin: _first,
      destination: _second,
      segmentModes: [SegmentMode.any],
    );

    expect(request.toJson(), {
      'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      'destination': {'latitude': 37.50, 'longitude': 127.03, 'name': 'B역'},
    });
  });

  test('PlanRequest toJson with an arrival time writes arrive in UTC', () {
    final request = PlanRequest(
      origin: _first,
      destination: _second,
      arrive: DateTime.fromMillisecondsSinceEpoch(1791158400000),
    );

    expect(request.toJson(), {
      'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A역'},
      'destination': {'latitude': 37.50, 'longitude': 127.03, 'name': 'B역'},
      'arrive': '2026-10-05T00:00:00.000Z',
    });
  });
}

void _registerFromJsonFullBodyTests() {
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
    expect(request.origin.latitude, 37.55);
    expect(request.origin.longitude, 126.97);
    expect(request.destination.name, 'B역');
    expect(request.destination.latitude, 37.50);
    expect(request.destination.longitude, 127.03);
    expect(request.via[0].name, 'C역');
    expect(request.via[1].name, 'D역');
    expect(request.via[1].latitude, 37.53);
    expect(request.via[1].longitude, 126.95);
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
}

void _registerFromJsonDefaultTests() {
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
