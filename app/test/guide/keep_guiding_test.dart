import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:geolocator/geolocator.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_screen.dart';
import 'package:seoul_route/guide/trace/unsent_traces.dart';
import 'package:seoul_route/itinerary/itinerary.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/plan/plan_request.dart';
import 'package:seoul_route/route/detail_screen.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../support/guide_harness.dart';

final _base = DateTime.now();

const _request = PlanRequest(
  origin: Place(name: '출발', address: '', latitude: 37.5, longitude: 127.0),
  destination: Place(
    name: '도착',
    address: '',
    latitude: 37.502,
    longitude: 127.0,
  ),
);

/// uploadFails 인 동안 샘플 업로드가 실패하는 서버.
class _UploadFailingApi extends ApiClient {
  _UploadFailingApi() : super(baseUrl: 'http://x', token: 't');

  bool uploadFails = true;
  int uploadedCount = 0;

  @override
  Future<String> startTrip() async => 'T';

  @override
  Future<void> uploadTraces(String tripId, List samples) async {
    if (uploadFails) throw ApiException(503, '서버 없음');
    uploadedCount += samples.length;
  }

  @override
  Future<Map<String, dynamic>> endTrip(String tripId) async => const {};
}

String _formatMinuteText(int minutes) =>
    _base.add(Duration(minutes: minutes)).toIso8601String();

Itinerary _makeItinerary(double toLatitude) => Itinerary(
  start: _formatMinuteText(0),
  end: _formatMinuteText(5),
  durationSeconds: 300,
  transferCount: 0,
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
      start: _formatMinuteText(0),
      end: _formatMinuteText(5),
    ),
  ],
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

  _registerRunningGuideTests();
}

void _registerRunningGuideTests() {
  // 그대로 교체하면 하던 안내가 못 보낸 위치 샘플이 사라진다.
  testWidgets('DetailScreen start when the running guide cannot upload keeps '
      'its samples on the phone and starts the new guide', (tester) async {
    final geolocator = FakeGeolocator();
    GeolocatorPlatform.instance = geolocator;
    final api = _UploadFailingApi();
    await _pumpGuideScreen(tester, api);
    final running = ActiveGuide.instance.current;
    await _feedUnuploadableSample(tester, geolocator);
    await _startNewGuide(tester, api);
    await _waitFor(tester, () => ActiveGuide.instance.current != running);
    api.uploadFails = false;
    await const UnsentTraces().send(api);

    expect(ActiveGuide.instance.current, isNotNull);
    expect(running!.ended, isTrue);
    expect(api.uploadedCount, 1);

    ActiveGuide.instance.clear();
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 10));
  });
}

Future<void> _pumpGuideScreen(WidgetTester tester, ApiClient api) async {
  await tester.pumpWidget(
    MaterialApp(
      home: Scaffold(
        body: GuideScreen(
          api: api,
          request: _request,
          itinerary: _makeItinerary(37.502),
          speak: (_) async {},
        ),
      ),
    ),
  );
  await _settle(tester);
}

Future<void> _feedUnuploadableSample(
  WidgetTester tester,
  FakeGeolocator geolocator,
) async {
  geolocator.controller.add(makePosition(37.5005, 127.0)); // 올리지 못할 샘플 하나
  await _settle(tester);
}

Future<void> _startNewGuide(WidgetTester tester, ApiClient api) async {
  await tester.pumpWidget(
    MaterialApp(
      home: DetailScreen(
        api: api,
        request: _request,
        itinerary: _makeItinerary(37.503),
      ),
    ),
  );
  await tester.pump();
  await tester.tap(find.text('안내 시작'));
  await tester.pumpAndSettle();
  await tester.tap(find.text('새로 시작'));
}
