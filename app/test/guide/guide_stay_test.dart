import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/guide_store.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/plan/plan_request.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

// 09:00~09:05 경유지(코엑스, 37.501)까지 도보 → 체류 30분 → 09:35~09:40 도착지(37.502)까지 도보.
final _itinerary = _makeViaItinerary([
  _makeWalkLegJson('코엑스', 37.5, 37.501, 0, 5, stay: true),
  _makeWalkLegJson('도착지', 37.501, 37.502, 35, 40),
], 40);
const _viaRequest = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: Place(
    name: '도착지',
    address: '',
    latitude: 37.502,
    longitude: 127.0,
  ),
  via: [Place(name: '코엑스', address: '', latitude: 37.501, longitude: 127.0)],
  viaStayMinutes: [30],
);
late DateTime _clock;

void main() {
  useGuideFixture();

  _registerStayTests();
}

void _registerStayTests() {
  // 이슈 #130
  group('Stay at a via place', () {
    _registerStayStartTests();
    _registerStayEndTests();
    _registerStayBeforeRideTests();
    _registerStayResumeTests();
    _registerStayTripTests();
    _registerStayExitTests();
  });
}

DateTime _makeTime(int minute) => DateTime(2026, 9, 20, 9, minute);
Map<String, dynamic> _makeWalkLegJson(
  String to,
  double fromLatitude,
  double toLatitude,
  int startMinutes,
  int endMinutes, {
  bool stay = false,
}) => {
  'mode': 'WALK',
  'duration_seconds': (endMinutes - startMinutes) * 60,
  'distance_meters': 111,
  'from_name': 'x',
  'to_name': to,
  'from_latitude': fromLatitude,
  'from_longitude': 127.0,
  'to_latitude': toLatitude,
  'to_longitude': 127.0,
  'start': _makeTime(startMinutes).toIso8601String(),
  'end': _makeTime(endMinutes).toIso8601String(),
  if (stay) 'stay_via': 1,
  if (stay) 'stay_seconds': 1800,
};
Itinerary _makeViaItinerary(List<Map<String, dynamic>> legs, int endMinutes) =>
    Itinerary.fromJson({
      'start': _makeTime(0).toIso8601String(),
      'end': _makeTime(endMinutes).toIso8601String(),
      'duration_seconds': endMinutes * 60,
      'transfers': 0,
      'walk_distance_meters': 222,
      'legs': legs,
    });

Future<GuideSession> _startAt(int minute, {Itinerary? route}) async {
  _clock = _makeTime(minute);
  final session = GuideSession(
    api: api,
    request: _viaRequest,
    itinerary: route ?? _itinerary,
    speak: (_) async {},
    store: store,
    clock: () => _clock,
  );
  ActiveGuide.instance.set(session);
  await session.start();
  return session;
}

/// 계획(09:05)보다 5분 늦은 09:10 에 경유지에 닿는다.
Future<GuideSession> _stayAtVia({Itinerary? route}) async {
  final session = await _startAt(10, route: route);
  await push(makePosition(37.501, 127.0));
  return session;
}

/// 09:11 부터 1분마다 도보 경로선에서 약 170m 떨어진(도착지 반경 밖) 자리 표본을 여섯 개 넣는다.
Future<void> _lookAround() async {
  for (var i = 0; i < 6; i++) {
    _clock = _makeTime(11 + i);
    await push(makePosition(37.5035, 127.0));
  }
}

void _registerStayStartTests() {
  test('GuideSession on reaching a stay via starts the stay and shifts the '
      'arrival by the delay', () async {
    final session = await _stayAtVia();

    expect(session.staying, isTrue);
    expect(session.tracker.index, 1);
    expect(session.stayUntil, DateTime(2026, 9, 20, 9, 40));
    // 계획 09:40 도착 + 경유지를 5분 늦게 떠남
    expect(session.arrival, DateTime(2026, 9, 20, 9, 45));
  });

  test('GuideSession while staying off the walking route does not '
      'replan', () async {
    final session = await _stayAtVia();
    await _lookAround();

    expect(api.planCalls, 0);
    expect(session.staying, isTrue);
  });

  test('GuideSession while staying at the end of the next leg does not '
      'advance the leg', () async {
    final session = await _stayAtVia(
      route: _makeViaItinerary([
        _makeWalkLegJson('코엑스', 37.5, 37.501, 0, 5, stay: true),
        _makeWalkLegJson('중간', 37.501, 37.502, 35, 40),
        _makeWalkLegJson('도착지', 37.502, 37.503, 40, 45),
      ], 45),
    );
    await push(makePosition(37.502, 127.0));

    expect(session.staying, isTrue);
    expect(session.tracker.index, 1);
  });
}

void _registerStayEndTests() {
  test('GuideSession at the stay end time ends the stay', () async {
    final session = await _stayAtVia();
    _clock = _makeTime(40);
    await push(makePosition(37.501, 127.0));

    expect(session.staying, isFalse);
  });

  // 09:20 출발은 계획(09:35)보다 이르므로 밀린 시간이 없다.
  test('GuideSession endStay ends the stay and measures the arrival from '
      'the departure now', () async {
    final session = await _stayAtVia();
    _clock = _makeTime(20);
    session.endStay();

    expect(session.staying, isFalse);
    expect(session.arrival, DateTime(2026, 9, 20, 9, 40));
  });
}

void _registerStayBeforeRideTests() {
  // 09:10 에 닿아 체류 끝은 09:40 이다. 계획(09:35)보다 늦은 09:36 에 끝내면 그 뒤 첫 열차(09:38)를 탄다.
  test('GuideSession endStay after walking away from the station waits for the '
      'first train after now', () async {
    api.liveArrivals = [
      DateTime(2026, 9, 20, 9, 38),
      DateTime(2026, 9, 20, 9, 48),
    ];
    final session = await _stayAtVia(
      route: _makeViaItinerary([
        _makeWalkLegJson('코엑스', 37.5, 37.501, 0, 5, stay: true),
        {
          ..._makeWalkLegJson('도착지', 37.501, 37.55, 35, 45),
          'mode': 'SUBWAY',
          'transit_leg': true,
          'route': '2호선',
          'next_stop': '역1',
        },
      ], 45),
    );
    await push(makePosition(37.5065, 127.0)); // 머무는 동안 역에서 약 600m 떨어진 곳에 다녀온다
    _clock = _makeTime(36);
    session.endStay();
    await pumpEventQueue();

    expect(session.waitingToBoard, isTrue);
    expect(session.arrival, DateTime(2026, 9, 20, 9, 48));
  });
}

void _registerStayResumeTests() {
  test('GuideSession resumed from a guide saved during a stay keeps '
      'staying until the saved time', () async {
    await _stayAtVia();
    final saved = await store.load(now: _makeTime(10));
    final resumed = GuideSession.resume(saved!, api: api, speak: (_) async {});

    expect(resumed.staying, isTrue);
    expect(resumed.stayUntil, DateTime(2026, 9, 20, 9, 40));

    resumed.dispose();
  });
}

void _registerStayTripTests() {
  // 도보 재탐색 응답에는 체류 표식이 없다.
  test('GuideSession replanning on the way to a stay via still starts the '
      'stay at the new leg end and saves the stay mark', () async {
    api.planGate = Completer<PlanResult>();
    final session = await _startAt(3);
    await push(makePosition(37.5005, 127.0015), count: 5); // 첫 도보 경로선에서 약 130m
    api.planGate!.complete(
      PlanResult(
        itineraries: [
          _makeViaItinerary([
            _makeWalkLegJson('코엑스', 37.5005, 37.501, 3, 6),
          ], 6),
        ],
      ),
    );
    await pumpEventQueue();
    _clock = _makeTime(10);
    await push(makePosition(37.501, 127.0));

    expect(api.planCalls, 1);
    expect(session.staying, isTrue);
    expect((await store.load(now: _makeTime(10)))!.legs.first.stayVia, 1);
  });

  test('GuideSession while staying near the destination does not end the '
      'trip', () async {
    final session = await _stayAtVia(
      route: _makeViaItinerary([
        _makeWalkLegJson('코엑스', 37.5, 37.501, 0, 5, stay: true),
        _makeWalkLegJson('도착지', 37.501, 37.5012, 35, 36),
      ], 36),
    );
    await push(makePosition(37.5012, 127.0), count: 3); // 경유지에서 약 22m 인 도착지

    expect(session.staying, isTrue);
    expect(api.ended, isEmpty);
  });
}

void _registerStayExitTests() {
  test('GuideSession resumed after the saved stay time has passed ends '
      'the stay on start', () async {
    await _stayAtVia();
    final saved = (await store.load(now: _makeTime(10)))!;
    // resume 은 기기 시계를 쓰므로 체류 끝을 지금보다 과거로 둔다.
    final resumed = GuideSession.resume(
      GuideSnapshot(
        tripId: saved.tripId,
        request: saved.request,
        itinerary: saved.itinerary,
        legs: saved.legs,
        legIndex: saved.legIndex,
        shift: saved.shift,
        startedAt: saved.startedAt,
        stayUntil: DateTime.now().subtract(const Duration(minutes: 20)),
      ),
      api: api,
      speak: (_) async {},
    );
    await resumed.start();

    expect(resumed.staying, isFalse);

    resumed.dispose();
  });

  test('GuideSession goToPreviousLeg while staying ends the stay', () async {
    final session = await _stayAtVia();
    session.goToPreviousLeg();

    expect(session.staying, isFalse);
    expect(session.tracker.index, 0);
  });
}
