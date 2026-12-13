import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/models/itinerary.dart';
import 'package:seoul_route/models/result_sort.dart';

/// 서버 응답 형식의 여정. 버스 한 구간의 노선 이름([route])으로 구분한다.
Map<String, dynamic> _it(
  String route, {
  required double durationSec,
  double departInSec = 0,
  int transfers = 0,
}) => {
  'start': 's',
  'end': 'e',
  'duration_sec': durationSec,
  'depart_in_sec': departInSec,
  'transfers': transfers,
  'walk_distance_m': 0.0,
  'legs': [
    {
      'mode': 'BUS',
      'route': route,
      'duration_sec': durationSec,
      'distance_m': 1000.0,
      'from_lat': 37.5,
      'from_lon': 127.0,
      'to_lat': 37.51,
      'to_lon': 127.01,
      'transit_leg': true,
    },
  ],
};

List<String> _routes(List<Itinerary> its) => [
  for (final it in its) it.legs.first.route,
];

/// r0~r39. 소요 시간은 번호를 3으로 나눈 나머지에 따라 60·61·62분이다.
List<Itinerary> _fortyWithTies() => [
  for (var i = 0; i < 40; i++)
    Itinerary.fromJson(_it('r$i', durationSec: (60 + i % 3) * 60.0)),
];

void main() {
  // 서버 순서(추천순): a 66분, b 62분, c 대기 포함 60분, d 대기 포함 62분(b 와 동률).
  final serverOrder = PlanResult.fromJson({
    'itineraries': [
      _it('a', durationSec: 66 * 60, transfers: 1),
      _it('b', durationSec: 62 * 60, transfers: 2),
      _it('c', durationSec: 59 * 60, departInSec: 60, transfers: 3),
      _it('d', durationSec: 54 * 60 + 10, departInSec: 8 * 60, transfers: 2),
    ],
  }).itineraries;

  test('sortItineraries with recommended keeps the server order', () {
    expect(_routes(sortItineraries(serverOrder, ResultSort.recommended)), [
      'a',
      'b',
      'c',
      'd',
    ]);
  });

  test('sortItineraries with fastest orders by minutes including the wait '
      'and keeps the server order on ties', () {
    expect(_routes(sortItineraries(serverOrder, ResultSort.fastest)), [
      'c',
      'b',
      'd',
      'a',
    ]);
  });

  // List.sort 는 33개 이상에서 안정 정렬이 아니다.
  test('sortItineraries with fastest and forty candidates keeps the server '
      'order on ties', () {
    expect(_routes(sortItineraries(_fortyWithTies(), ResultSort.fastest)), [
      'r0', 'r3', 'r6', 'r9', 'r12', 'r15', 'r18', //
      'r21', 'r24', 'r27', 'r30', 'r33', 'r36', 'r39', //
      'r1', 'r4', 'r7', 'r10', 'r13', 'r16', 'r19', //
      'r22', 'r25', 'r28', 'r31', 'r34', 'r37', //
      'r2', 'r5', 'r8', 'r11', 'r14', 'r17', 'r20', //
      'r23', 'r26', 'r29', 'r32', 'r35', 'r38', //
    ]);
  });
}
