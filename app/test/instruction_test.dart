import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/instruction.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/route/fast_exit.dart';
import 'package:seoul_route/route/itinerary.dart';
import 'package:seoul_route/route/leg_detail.dart';
import 'package:seoul_route/route/plan_request.dart';

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: Place(
    name: '도착',
    address: '',
    latitude: 37.52,
    longitude: 127.04,
  ),
);

Leg _makeLeg(
  String mode, {
  bool transit = false,
  String route = '',
  String headsign = '',
  String toName = 'b',
  List<WalkStep> steps = const [],
  List<FastExitFacility> fastExit = const [],
}) => Leg(
  mode: mode,
  durationSeconds: 300,
  distanceMeters: 300,
  fromName: 'a',
  toName: toName,
  fromLatitude: 37.5,
  fromLongitude: 127.0,
  toLatitude: 37.502,
  toLongitude: 127.0,
  route: route,
  rentedBike: false,
  transitLeg: transit,
  polyline: '',
  start: '',
  end: '',
  headsign: headsign,
  steps: steps,
  fastExit: fastExit,
);

Itinerary _makeItinerary(List<Leg> legs) => Itinerary(
  start: '',
  end: '',
  durationSeconds: 1800,
  transfers: 0,
  walkDistanceMeters: 500,
  legs: legs,
);

/// 하차역 설비가 [fastExit] 인 2호선 구간.
Leg _makeLine2Leg(List<FastExitFacility> fastExit) => _makeLeg(
  'SUBWAY',
  transit: true,
  route: '2호선',
  headsign: '성수',
  toName: '잠실',
  fastExit: fastExit,
);

const _exitAndTransfer = [
  FastExitFacility(name: '에스컬레이터', doors: ['3-3', '8-1', '9-4']),
  FastExitFacility(name: '계단', doors: ['2-1']),
  FastExitFacility(name: '환승통로 계단', doors: ['5-2']),
];

void main() {
  _registerStraightStepTests();
  _registerNextLegFacilityTests();
  _registerFacilityFallbackTests();
}

Itinerary _buildStraightStepsItinerary() {
  return _makeItinerary([
    _makeLeg(
      'WALK',
      toName: '역',
      steps: const [
        WalkStep(
          direction: 'DEPART',
          distanceMeters: 96,
          latitude: 37.5,
          longitude: 127.0,
        ),
        WalkStep(
          direction: 'CONTINUE',
          distanceMeters: 19,
          latitude: 37.5009,
          longitude: 127.0,
        ),
        WalkStep(
          direction: 'CONTINUE',
          distanceMeters: 7,
          latitude: 37.501,
          longitude: 127.0,
        ),
        WalkStep(
          direction: 'LEFT',
          distanceMeters: 32,
          latitude: 37.5011,
          longitude: 127.0,
        ),
      ],
    ),
  ]);
}

void _registerStraightStepTests() {
  test('buildInstruction on straight steps before a turn sums their '
      'distances', () {
    final walk = _buildStraightStepsItinerary();
    final instruction = buildInstruction(
      request: _request,
      itinerary: walk,
      legIndex: 0,
      stepIndex: 0,
      stepRemainMeters: 56,
    );

    expect(instruction.now, '80m 직진 후 좌회전');
    expect(instruction.utterance, '120m 직진 후 좌회전');
  });
}

void _registerNextLegFacilityTests() {
  test('buildInstruction with a subway transfer next picks the transfer '
      'passage facility', () {
    final instruction = buildInstruction(
      request: _request,
      itinerary: _makeItinerary([
        _makeLine2Leg(_exitAndTransfer),
        _makeLeg('WALK', toName: '잠실'),
        _makeLeg('SUBWAY', transit: true, route: '8호선', headsign: '모란'),
      ]),
      legIndex: 0,
      remainingStops: 2,
    );

    expect(instruction.utterance, endsWith('. 환승통로 계단과 가까운 5번 칸 2번 문 쪽에서 타세요'));
  });

  test('buildInstruction with a bus next picks the exit side facility', () {
    final instruction = buildInstruction(
      request: _request,
      itinerary: _makeItinerary([
        _makeLine2Leg(_exitAndTransfer),
        _makeLeg('WALK'),
        _makeLeg('BUS', transit: true, route: '402'),
      ]),
      legIndex: 0,
      remainingStops: 2,
    );

    expect(
      instruction.utterance,
      endsWith('. 에스컬레이터와 가까운 3번 칸 3번 문이나 8번 칸 1번 문 쪽에서 타세요'),
    );
  });
}

void _registerFacilityFallbackTests() {
  test('buildInstruction with no exit side facility falls back to the first '
      'facility', () {
    final instruction = buildInstruction(
      request: _request,
      itinerary: _makeItinerary([
        _makeLine2Leg(const [
          FastExitFacility(name: '환승통로 에스컬레이터', doors: ['1-1']),
        ]),
        _makeLeg('WALK'),
      ]),
      legIndex: 0,
      remainingStops: 2,
    );

    expect(
      instruction.utterance,
      endsWith('. 환승통로 에스컬레이터와 가까운 1번 칸 1번 문 쪽에서 타세요'),
    );
  });
}
