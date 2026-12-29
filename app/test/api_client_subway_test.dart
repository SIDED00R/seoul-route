import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/itinerary/itinerary.dart';

final _leg = Leg.fromJson(const {
  'mode': 'SUBWAY',
  'duration_seconds': 120,
  'distance_meters': 1100,
  'from_name': '서울역',
  'to_name': '시청',
  'from_latitude': 37.5547,
  'from_longitude': 126.9707,
  'to_latitude': 37.5637,
  'to_longitude': 126.977,
  'route': '1호선',
  'transit_leg': true,
  'next_stop': '시청',
});

/// path 요청에만 body 를 주고 나머지는 404 인 서버에 call 을 보낸다.
Future<T> _callWithReply<T>(
  String path,
  String body,
  Future<T> Function(ApiClient api) call,
) => http.runWithClient(
  () => call(ApiClient(baseUrl: 'http://server', token: 't')),
  () => MockClient(
    (request) async => request.url.path == path
        ? http.Response(
            body,
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          )
        : http.Response('', 404),
  ),
);

// 이 네 요청을 부르는 쪽은 오류를 삼킨다. 응답 키가 어긋나면 기능만 조용히 꺼진다.
void main() {
  _registerNextTrainTests();
  _registerGroundPressureTests();
  _registerNearestStationTests();
  _registerSurfaceTrackTests();
}

void _registerNextTrainTests() {
  test('ApiClient fetchNextTrains with an arriving train reads every '
      'field', () async {
    final trains = await _callWithReply(
      '/subway/arrivals',
      '{"arrivals":[{"seconds":95,"destination":"인천","express":true,'
          '"platform":"2"}]}',
      (api) => api.fetchNextTrains(_leg, () => DateTime(2026, 9, 18, 9)),
    );

    expect(trains.single.arrivesAt, DateTime(2026, 9, 18, 9, 1, 35));
    expect(trains.single.destination, '인천');
    expect(trains.single.express, isTrue);
    expect(trains.single.platform, '2');
  });
}

void _registerGroundPressureTests() {
  test('ApiClient fetchStationGroundPressure near a station reads the '
      'pressure', () async {
    final pressureHpa = await _callWithReply(
      '/subway/ground-pressure',
      '{"pressure_hpa":1013.2}',
      (api) => api.fetchStationGroundPressure(37.5547, 126.9707),
    );

    expect(pressureHpa, 1013.2);
  });
}

void _registerNearestStationTests() {
  test('ApiClient fetchNearestStation near a station reads every '
      'field', () async {
    final station = await _callWithReply(
      '/subway/nearest-station',
      '{"station":{"name":"서울역","latitude":37.5547,"longitude":126.9707,'
          '"platform_depths_meters":[18.5,-3],"unknown_underground":true,'
          '"unknown_surface":false,"all_depths_known":false}}',
      (api) => api.fetchNearestStation(37.555, 126.971),
    );

    expect(station!.name, '서울역');
    expect(station.position, const LatLng(37.5547, 126.9707));
    expect(station.platformDepthsMeters, [18.5, -3]);
    expect(station.unknownUnderground, isTrue);
    expect(station.unknownSurface, isFalse);
  });
}

void _registerSurfaceTrackTests() {
  test('ApiClient isOnSurfaceTrack on the track returns true', () async {
    final onTrack = await _callWithReply(
      '/subway/surface-track',
      '{"on_track":true}',
      (api) => api.isOnSurfaceTrack(const [LatLng(37.5547, 126.9707)]),
    );

    expect(onTrack, isTrue);
  });
}
