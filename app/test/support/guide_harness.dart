import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/guide/deviation/nearby_station.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/plan/plan_request.dart';

/// 위치 스트림에 테스트가 표본을 밀어 넣는 가짜 위치 제공자.
class FakeGeolocator extends GeolocatorPlatform {
  final controller = StreamController<Position>.broadcast();
  LocationPermission permission = LocationPermission.whileInUse;
  bool serviceEnabled = true;

  /// 권한을 확인하는 동안(플랫폼 왕복) 할 일. 복원 중 새 안내가 끼어드는 상황을 흉내 낸다.
  void Function()? onCheckPermission;

  @override
  Future<LocationPermission> checkPermission() async {
    onCheckPermission?.call();
    return permission;
  }

  @override
  Future<bool> isLocationServiceEnabled() async => serviceEnabled;

  @override
  Stream<Position> getPositionStream({LocationSettings? locationSettings}) =>
      controller.stream;
}

/// 재탐색 요청을 적어 두고 정해 둔 응답을 주는 서버.
class ReplanApi extends ApiClient {
  ReplanApi() : super(baseUrl: 'http://x', token: 't');

  final List<PlanRequest> plans = [];
  PlanResult reply = const PlanResult(itineraries: []);

  /// 응답을 붙잡아 두고 테스트가 순서를 정한다.
  Completer<PlanResult>? held;
  bool fail = false;

  /// 어디서 물어도 답하는 가까운 역.
  NearbyStation? station;

  @override
  Future<NearbyStation?> fetchNearestStation(
    double latitude,
    double longitude,
  ) async => station;

  /// 어디서 물어도 답하는 가까운 역 지상의 기압.
  double? stationGroundHpa;

  @override
  Future<double?> fetchStationGroundPressure(
    double latitude,
    double longitude,
  ) async => stationGroundHpa;

  /// 지상 선로 위인지 물은 자리들과, 어디서 물어도 답하는 값.
  final List<List<LatLng>> trackQueries = [];
  bool onSurfaceTrack = false;

  @override
  Future<bool> isOnSurfaceTrack(List<LatLng> points) async {
    trackQueries.add(points);
    return onSurfaceTrack;
  }

  @override
  Future<String> startTrip() async => 'T1';

  @override
  Future<void> uploadTraces(String tripId, List samples) async {}

  @override
  Future<Map<String, dynamic>> endTrip(String tripId) async => const {};

  @override
  Future<PlanResult> plan(PlanRequest request) async {
    plans.add(request);
    if (fail) throw ApiException(502, '서버 없음');
    final pending = held;
    return pending == null ? reply : pending.future;
  }
}

Position makePosition(
  double latitude,
  double longitude, {
  double accuracyMeters = 8,
  double speedMetersPerSecond = 0,
  DateTime? timestamp,
}) => Position(
  latitude: latitude,
  longitude: longitude,
  timestamp: timestamp ?? DateTime.now(),
  accuracy: accuracyMeters,
  altitude: 0,
  altitudeAccuracy: 0,
  heading: 0,
  headingAccuracy: 0,
  speed: speedMetersPerSecond,
  speedAccuracy: 0,
);

/// 위치 표본 하나가 세션과 화면에 반영될 만큼 프레임을 돌린다.
Future<void> settle(WidgetTester tester) async {
  for (var i = 0; i < 10; i++) {
    await tester.pump();
  }
}
