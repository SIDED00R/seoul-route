import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/location/current_location.dart';

/// 위치 권한·서비스는 켜진 것으로 보고 고정 좌표를 돌려준다.
class _FakeGeolocator extends GeolocatorPlatform {
  @override
  Future<bool> isLocationServiceEnabled() async => true;

  @override
  Future<LocationPermission> checkPermission() async =>
      LocationPermission.whileInUse;

  @override
  Future<Position> getCurrentPosition({
    LocationSettings? locationSettings,
  }) async => Position(
    latitude: 37.5547,
    longitude: 126.9707,
    timestamp: DateTime.utc(2026, 9, 28, 8, 16),
    accuracy: 12,
    altitude: 0,
    altitudeAccuracy: 0,
    heading: 0,
    headingAccuracy: 0,
    speed: 0,
    speedAccuracy: 0,
  );
}

/// 좌표 → 이름 조회에 역 이름을 돌려주는 서버.
class _StationNamingApi extends ApiClient {
  _StationNamingApi() : super(baseUrl: 'http://x', token: 't');

  @override
  Future<({String address, String name})> reversePlace(
    double latitude,
    double longitude,
  ) async => (name: '서울역', address: '서울 중구 세종대로 2');
}

void main() {
  // 서버는 첫 낱말이 "…역" 인 출발지 이름만 근처 역으로 앵커링한다. 현재 위치는 좌표 출발이어야 한다.
  test('locateCurrentPlace with a station building name keeps the coordinates '
      'and puts the station after the first word', () async {
    GeolocatorPlatform.instance = _FakeGeolocator();
    final place = await locateCurrentPlace(_StationNamingApi());

    expect(place.name, '현재 위치 · 서울역');
    expect(place.latitude, 37.5547);
    expect(place.longitude, 126.9707);
  });
}
