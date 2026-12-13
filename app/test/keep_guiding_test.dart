import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:seoul_route/api/client.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/models/itinerary.dart';
import 'package:seoul_route/models/place.dart';
import 'package:seoul_route/models/plan_request.dart';
import 'package:seoul_route/screens/detail_screen.dart';
import 'package:seoul_route/screens/guide_screen.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// 위치 스트림에 표본을 밀어 넣는 가짜 위치 제공자.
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

/// 샘플 업로드가 늘 실패하는 서버 — 종료가 못 보낸 샘플을 남기고 실패한다.
class _UploadFailingApi extends ApiClient {
  _UploadFailingApi() : super(baseUrl: 'http://x', token: 't');

  int startCalls = 0;

  @override
  Future<String> startTrip() async {
    startCalls++;
    return 'T$startCalls';
  }

  @override
  Future<void> uploadTraces(String tripId, List samples) async {
    throw ApiException(503, '서버 없음');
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

final _base = DateTime.now();
String _t(int m) => _base.add(Duration(minutes: m)).toIso8601String();

Itinerary _itin(double toLatitude) => Itinerary(
  start: _t(0),
  end: _t(5),
  durationSeconds: 300,
  transfers: 0,
  walkDistanceMeters: 222,
  legs: [
    Leg(
      mode: 'WALK',
      durationSeconds: 300,
      distanceMeters: 222,
      fromName: 'Origin',
      toName: 'Destination',
      fromLatitude: 37.5,
      fromLongitude: 127.0,
      toLatitude: toLatitude,
      toLongitude: 127.0,
      route: '',
      rentedBike: false,
      transitLeg: false,
      polyline: '',
      start: _t(0),
      end: _t(5),
    ),
  ],
);

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', lat: 37.5, lon: 127.0),
  destination: Place(name: '도착', address: '', lat: 37.502, lon: 127.0),
);

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 6; i++) {
    await tester.pump(const Duration(milliseconds: 10));
  }
}

/// runAsync 로 실제 비동기를 흘린다.
Future<void> _waitFor(WidgetTester tester, bool Function() done) async {
  for (var i = 0; i < 50 && !done(); i++) {
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 20)),
    );
    await tester.pump();
  }
}

void main() {
  const permission = MethodChannel('seoul_route/notification_permission');
  const status = MethodChannel('seoul_route/guide_status');
  const pathProvider = MethodChannel('plugins.flutter.io/path_provider');

  setUp(() {
    ActiveGuide.instance.clear();
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(permission, (call) async => true);
    messenger.setMockMethodCallHandler(status, (call) async => null);
    // 상세 화면 지도의 타일 캐시 폴더 조회. 응답이 없으면 runAsync 중에 MissingPluginException 이 난다.
    messenger.setMockMethodCallHandler(
      pathProvider,
      (call) async => Directory.systemTemp.path,
    );
  });

  tearDown(() {
    ActiveGuide.instance.clear();
    final messenger =
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(permission, null);
    messenger.setMockMethodCallHandler(status, null);
    messenger.setMockMethodCallHandler(pathProvider, null);
  });

  // 그대로 교체하면 하던 안내가 못 보낸 위치 샘플이 사라진다.
  testWidgets('DetailScreen start when the running guide cannot be ended and '
      'the discard prompt is cancelled keeps the running guide', (
    tester,
  ) async {
    final geo = _Geo();
    GeolocatorPlatform.instance = geo;
    final api = _UploadFailingApi();
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: GuideScreen(
            api: api,
            request: _request,
            itinerary: _itin(37.502),
            speak: (_) async {},
          ),
        ),
      ),
    );
    await _settle(tester);
    final running = ActiveGuide.instance.current;
    geo.controller.add(_pos(37.5005, 127.0)); // 올리지 못할 샘플 하나
    await _settle(tester);
    await tester.pumpWidget(
      MaterialApp(
        home: DetailScreen(
          api: api,
          request: _request,
          itinerary: _itin(37.503),
          index: 0,
        ),
      ),
    );
    await tester.pump();
    await tester.tap(find.text('안내 시작'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('새로 시작'));
    await _waitFor(tester, () => find.text('취소').evaluate().isNotEmpty);
    await tester.tap(find.text('취소'));
    await tester.pumpAndSettle();

    expect(ActiveGuide.instance.current, same(running));
    expect(running!.uploader!.pending, 1);
    expect(api.startCalls, 1);

    ActiveGuide.instance.clear();
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 10));
  });
}
