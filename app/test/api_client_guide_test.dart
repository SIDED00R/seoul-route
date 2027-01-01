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

/// 주소가 path 로 시작하는 요청에만 body 를 주고 나머지는 404 인 서버에 call 을 보낸다.
Future<T> _callWithReply<T>(
  String path,
  String body,
  Future<T> Function(ApiClient api) call,
) => http.runWithClient(
  () => call(ApiClient(baseUrl: 'http://server', token: 't')),
  () => MockClient(
    (request) async => '${request.url}'.startsWith('http://server$path')
        ? http.Response(
            body,
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          )
        : http.Response('', 404),
  ),
);

final _busLeg = Leg.fromJson(const {
  'mode': 'BUS',
  'duration_seconds': 300,
  'distance_meters': 1100,
  'from_name': '서울역버스환승센터',
  'to_name': '시청앞',
  'from_latitude': 37.5547,
  'from_longitude': 126.9707,
  'to_latitude': 37.5637,
  'to_longitude': 126.977,
  'route': '402',
  'route_id': 'seoul:B_100100063',
  'from_stop_id': 'seoul:BS_101000001',
  'transit_leg': true,
});

// 이 요청들을 부르는 쪽은 오류를 삼킨다. 응답 키가 어긋나면 기능만 조용히 꺼진다.
void main() {
  _registerNextArrivalTests();
  _registerGroundPressureTests();
  _registerNearestStationTests();
  _registerSurfaceTrackTests();
}

void _registerNextArrivalTests() {
  test('ApiClient fetchNextArrivals with an arriving train reads every '
      'field', () async {
    final reply = await _callWithReply(
      '/subway/arrivals',
      '{"arrivals":[{"seconds":95,"destination":"인천","express":true,'
          '"platform":"2"}]}',
      (api) => api.fetchNextArrivals(_leg, () => DateTime(2026, 9, 18, 9)),
    );

    final train = reply.arrivals.single;
    expect(train.arrivesAt, DateTime(2026, 9, 18, 9, 1, 35));
    expect(train.destination, '인천');
    expect(train.express, isTrue);
    expect(train.platform, '2');
  });

  test('ApiClient fetchNextArrivals for a bus reads the times and the end of '
      'service', () async {
    final reply = await _callWithReply(
      '/bus/arrivals?route_id=seoul%3AB_100100063&stop_id=seoul%3ABS_101000001'
          '&route=402',
      '{"arrivals":[{"seconds":95}],"ended":true}',
      (api) => api.fetchNextArrivals(_busLeg, () => DateTime(2026, 9, 18, 9)),
    );

    expect(reply.arrivals.single.arrivesAt, DateTime(2026, 9, 18, 9, 1, 35));
    expect(reply.ended, isTrue);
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
