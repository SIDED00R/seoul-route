import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:seoul_route/api/client.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_session.dart';
import 'package:seoul_route/guide/guide_store.dart';
import 'package:seoul_route/models/itinerary.dart';
import 'package:seoul_route/models/place.dart';
import 'package:seoul_route/models/plan_request.dart';
import 'package:seoul_route/models/trace_sample.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _Geo extends GeolocatorPlatform {
  final controller = StreamController<Position>.broadcast();

  @override
  Future<LocationPermission> checkPermission() async =>
      LocationPermission.whileInUse;

  @override
  Future<bool> isLocationServiceEnabled() async => true;

  @override
  Stream<Position> getPositionStream({LocationSettings? locationSettings}) =>
      controller.stream;
}

class _Api extends ApiClient {
  _Api() : super(baseUrl: 'http://x', token: 't');

  bool uploadFails = false;

  /// 있으면 종료 요청이 이것을 던진다.
  Object? endError;
  final List<String> ended = [];
  final List<TraceSample> uploaded = [];

  @override
  Future<String> startTrip() async => 'T1';

  @override
  Future<void> uploadTraces(String tripId, List samples) async {
    if (uploadFails) throw ApiException(503, '서버 없음');
    uploaded.addAll(samples.cast<TraceSample>());
  }

  @override
  Future<Map<String, dynamic>> endTrip(String tripId) async {
    ended.add(tripId);
    final e = endError;
    if (e != null) throw e;
    return const {};
  }
}

Position _pos(double lat, double lon) => Position(
  latitude: lat,
  longitude: lon,
  timestamp: DateTime.now(),
  accuracy: 8,
  altitude: 0,
  altitudeAccuracy: 0,
  heading: 0,
  headingAccuracy: 0,
  speed: 0,
  speedAccuracy: 0,
);

// 출발(37.5) → 중간(37.501) → 도착지(37.502). 0.001도 ≈ 111m.
Map<String, dynamic> _legJson({
  required String to,
  required double fromLatitude,
  required double toLatitude,
}) => {
  'mode': 'WALK',
  'duration_seconds': 300,
  'distance_meters': 111,
  'from_name': '출발',
  'to_name': to,
  'from_latitude': fromLatitude,
  'from_longitude': 127.0,
  'to_latitude': toLatitude,
  'to_longitude': 127.0,
  'start': '2026-09-20T09:00:00+09:00',
  'end': '2026-09-20T09:05:00+09:00',
};

final _itinerary = Itinerary.fromJson({
  'start': '2026-09-20T09:00:00+09:00',
  'end': '2026-09-20T09:05:00+09:00',
  'duration_seconds': 300,
  'transfers': 0,
  'walk_distance_meters': 222,
  'legs': [
    _legJson(to: '중간', fromLatitude: 37.5, toLatitude: 37.501),
    _legJson(to: '도착지', fromLatitude: 37.501, toLatitude: 37.502),
  ],
});

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', lat: 37.5, lon: 127.0),
  destination: Place(name: '도착지', address: '', lat: 37.502, lon: 127.0),
);

// 종료가 실패해 이어지는 안내의 주기 업로드.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const statusChannel = MethodChannel('seoul_route/guide_status');
  const permChannel = MethodChannel('seoul_route/notification_permission');
  late _Geo geo;
  late _Api api;

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(statusChannel, (_) async => null);
    messenger.setMockMethodCallHandler(permChannel, (_) async => true);
    geo = _Geo();
    GeolocatorPlatform.instance = geo;
    api = _Api();
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(statusChannel, null);
    messenger.setMockMethodCallHandler(permChannel, null);
  });

  GuideSession newSession() {
    final s = GuideSession(
      api: api,
      request: _request,
      itinerary: _itinerary,
      speak: (_) async {},
      store: const GuideStore(),
    );
    ActiveGuide.instance.set(s);
    return s;
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 10; i++) {
      await tester.pump();
    }
  }

  /// 안내를 시작하고, 사용자가 누른 종료가 실패한 뒤 위치 표본 하나를 받은 상태로 만든다.
  Future<void> failEndThenSample(WidgetTester tester) async {
    final s = newSession();
    unawaited(s.start());
    await settle(tester);
    unawaited(s.end());
    await settle(tester);
    geo.controller.add(_pos(37.5003, 127.0));
    await settle(tester);
  }

  // 주기 업로드는 세션을 만든 영역의 타이머라 testWidgets 의 가짜 시계로 흘린다.
  testWidgets('GuideSession end when the server answers the end with an error '
      'uploads later samples on the periodic upload', (tester) async {
    api.endError = ApiException(503, '서버 없음');
    await failEndThenSample(tester);
    await tester.pump(const Duration(seconds: 31));
    await settle(tester);

    expect(api.uploaded.length, 1);

    ActiveGuide.instance.clear();
    await tester.pump(GuideSession.tickInterval);
  });

  testWidgets('GuideSession end when the end request loses the connection '
      'uploads later samples on the periodic upload', (tester) async {
    api.endError = Exception('연결 끊김');
    await failEndThenSample(tester);
    await tester.pump(const Duration(seconds: 31));
    await settle(tester);

    expect(api.uploaded.length, 1);

    ActiveGuide.instance.clear();
    await tester.pump(GuideSession.tickInterval);
  });

  testWidgets('GuideSession end when the sample upload fails uploads the kept '
      'sample on the periodic upload', (tester) async {
    final s = newSession();
    unawaited(s.start());
    await settle(tester);
    api.uploadFails = true;
    geo.controller.add(_pos(37.5003, 127.0));
    await settle(tester);
    unawaited(s.end());
    await settle(tester);
    api.uploadFails = false;
    await tester.pump(const Duration(seconds: 31));
    await settle(tester);

    expect(api.uploaded.length, 1);

    ActiveGuide.instance.clear();
    await tester.pump(GuideSession.tickInterval);
  });
}
