import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/guide_store.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/route/itinerary.dart';
import 'package:seoul_route/route/plan_request.dart';
import 'package:shared_preferences/shared_preferences.dart';

final _request = PlanRequest(
  origin: const Place(
    name: '출발',
    address: '서울 어딘가',
    latitude: 37.5,
    longitude: 127.0,
  ),
  destination: const Place(
    name: '도착지',
    address: '서울 어딘가',
    latitude: 37.502,
    longitude: 127.0,
  ),
  via: const [
    Place(name: '경유', address: '', latitude: 37.501, longitude: 127.001),
  ],
  segmentModes: const [SegmentMode.walk, SegmentMode.bike],
);

Map<String, dynamic> _makeLegJson(
  String to,
  double toLatitude, {
  String polyline = 'abc',
}) => {
  'mode': 'WALK',
  'duration_seconds': 300,
  'distance_meters': 222,
  'from_name': '출발',
  'to_name': to,
  'from_latitude': 37.5,
  'from_longitude': 127.0,
  'to_latitude': toLatitude,
  'to_longitude': 127.0,
  'polyline': polyline,
  'start': '2026-09-20T09:00:00+09:00',
  'end': '2026-09-20T09:05:00+09:00',
  'crossings': 2,
  'crossing_wait_seconds': 76,
  'steps': [
    {
      'direction': 'DEPART',
      'street': '테헤란로',
      'distance_meters': 120,
      'latitude': 37.5,
      'longitude': 127.0,
    },
  ],
};

Map<String, dynamic> _makeItineraryJson(List<Map<String, dynamic>> legs) => {
  'start': '2026-09-20T09:00:00+09:00',
  'end': '2026-09-20T09:05:00+09:00',
  'duration_seconds': 300,
  'transfers': 0,
  'walk_distance_meters': 222,
  'legs': legs,
};

/// polyline 은 저장·되읽기만 볼 때는 아무 값이나 되지만, 안내로 이어받으려면 디코딩되는 값(빈 값 = 양끝 직선)
GuideSnapshot _makeSnapshot(
  String startedAt, {
  String? arrival,
  String polyline = 'abc',
}) {
  final legs = [
    _makeLegJson('경유', 37.501, polyline: polyline),
    _makeLegJson('도착지', 37.502, polyline: polyline),
  ];
  return GuideSnapshot(
    tripId: 'T1',
    request: _request,
    itinerary: Itinerary.fromJson(_makeItineraryJson(legs)),
    legs: [for (final legJson in legs) Leg.fromJson(legJson)],
    legIndex: 1,
    shift: const Duration(seconds: 95),
    startedAt: DateTime.parse(startedAt),
    arrival: arrival == null ? null : DateTime.parse(arrival),
  );
}

void main() {
  const store = GuideStore();
  final now = DateTime.parse('2026-09-20T10:00:00+09:00');

  setUp(() => SharedPreferences.setMockInitialValues(<String, Object>{}));

  _registerSaveLoadTests(store, now);
  _registerResumeTests();
  _registerExpiryTests(store, now);
  _registerInvalidValueTests(store, now);
  _registerClearTests(store, now);
}

void _registerSaveLoadTests(GuideStore store, DateTime now) {
  test('GuideStore load after save returns the saved guide', () async {
    await store.save(_makeSnapshot('2026-09-20T09:40:00+09:00'));
    final got = await store.load(now: now);

    expect(got!.tripId, 'T1');
    expect(got.legIndex, 1);
    expect(got.shift, const Duration(seconds: 95));
    expect(got.startedAt, DateTime.parse('2026-09-20T09:40:00+09:00'));
    expect(got.arrival, isNull);
    expect(got.request.destination.name, '도착지');
    expect(got.request.via.single.latitude, 37.501);
    expect(got.request.segmentModes, [SegmentMode.walk, SegmentMode.bike]);
    // leg 는 원본 JSON 을 그대로 남기므로 폴리라인·횡단보도·단계까지 살아 있어야 한다.
    expect(got.legs.length, 2);
    expect(got.legs[1].toName, '도착지');
    expect(got.legs[1].polyline, 'abc');
    expect(got.legs[1].crossings, 2);
    expect(got.legs[1].steps.single.street, '테헤란로');
    expect(got.itinerary.legs.length, 2);
    expect(got.itinerary.durationSeconds, 300);
  });

  test('GuideStore load after save with a replanned arrival returns the '
      'arrival', () async {
    await store.save(
      _makeSnapshot(
        '2026-09-20T09:40:00+09:00',
        arrival: '2026-09-20T10:40:00+09:00',
      ),
    );
    final got = await store.load(now: now);

    expect(got!.arrival, DateTime.parse('2026-09-20T10:40:00+09:00'));
  });
}

void _registerResumeTests() {
  // start() 를 부르지 않은 세션이라 위치 스트림·타이머가 없어 놓을 것이 없다.
  test('GuideSession resume with a replanned arrival shifts that arrival', () {
    final resumed = GuideSession.resume(
      _makeSnapshot(
        '2026-09-20T09:40:00+09:00',
        arrival: '2026-09-20T10:40:00+09:00',
        polyline: '',
      ),
      api: ApiClient(baseUrl: 'http://x', token: 't'),
    );

    expect(resumed.arrival, DateTime.parse('2026-09-20T10:41:35+09:00'));
  });

  test('GuideSession resume without a replanned arrival shifts the itinerary '
      'end', () {
    final resumed = GuideSession.resume(
      _makeSnapshot('2026-09-20T09:40:00+09:00', polyline: ''),
      api: ApiClient(baseUrl: 'http://x', token: 't'),
    );

    expect(resumed.arrival, DateTime.parse('2026-09-20T09:06:35+09:00'));
  });
}

void _registerExpiryTests(GuideStore store, DateTime now) {
  test('GuideStore load with a guide started 6 hours and 1 second ago deletes '
      'it', () async {
    await store.save(_makeSnapshot('2026-09-20T03:59:59+09:00'));

    expect(await store.load(now: now), isNull);
    expect(
      (await SharedPreferences.getInstance()).getString('active_guide'),
      isNull,
    );
  });

  test('GuideStore load with a guide started exactly 6 hours ago returns '
      'it', () async {
    await store.save(_makeSnapshot('2026-09-20T04:00:00+09:00'));

    expect((await store.load(now: now))!.tripId, 'T1');
  });
}

void _registerInvalidValueTests(GuideStore store, DateTime now) {
  test('GuideStore load with an unreadable value deletes it', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{
      'active_guide': '{"trip_id":',
    });

    expect(await store.load(now: now), isNull);
    expect(
      (await SharedPreferences.getInstance()).getString('active_guide'),
      isNull,
    );
  });

  // 키 이름을 바꾸기 전 앱이 남긴 안내다. 일부만 읽어 좌표 없는 안내를 되살리면 안 된다.
  test('GuideStore load with a guide saved under the old keys deletes '
      'it', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{
      'active_guide':
          '{"trip_id":"T1","request":{"origin":{"lat":37.5,"lon":127.0,'
          '"name":"출발"},"destination":{"lat":37.502,"lon":127.0,'
          '"name":"도착지"}},"itinerary":{"start":"2026-09-20T09:00:00+09:00",'
          '"end":"2026-09-20T09:05:00+09:00","duration_sec":300,"transfers":0,'
          '"walk_distance_m":222,"legs":[]},"legs":[],"leg_index":0,'
          '"shift_sec":95,"started_at":"2026-09-20T09:40:00+09:00"}',
    });

    expect(await store.load(now: now), isNull);
    expect(
      (await SharedPreferences.getInstance()).getString('active_guide'),
      isNull,
    );
  });
}

void _registerClearTests(GuideStore store, DateTime now) {
  test('GuideStore clear after save removes the saved guide', () async {
    await store.save(_makeSnapshot('2026-09-20T09:40:00+09:00'));
    await store.clear();

    expect(await store.load(now: now), isNull);
  });
}
