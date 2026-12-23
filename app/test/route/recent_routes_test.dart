import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/route/plan_request.dart';
import 'package:seoul_route/route/recent_route.dart';
import 'package:seoul_route/route/recent_routes_section.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// 정해 둔 최근 경로를 돌려주는 서버.
class _Api extends ApiClient {
  _Api({required this.routes, this.delay = Duration.zero, super.token = 't'})
    : super(baseUrl: 'http://x');

  final List<Map<String, dynamic>> routes;
  final Duration delay;

  @override
  Future<List<RecentRoute>> fetchRecentRoutes() async {
    if (delay > Duration.zero) await Future<void>.delayed(delay);
    return routes.map(RecentRoute.fromJson).toList();
  }
}

Map<String, dynamic> _makeRow(String from, String to) => {
  'request': {
    'origin': {'latitude': 37.5547, 'longitude': 126.9707, 'name': from},
    'destination': {'latitude': 37.4979, 'longitude': 127.0276, 'name': to},
  },
  'searched_at': '2026-09-28T08:16:00Z',
};

Widget _buildSection(_Api api) => MaterialApp(
  home: Scaffold(
    body: RecentRoutesSection(api: api, onPick: (_) {}),
  ),
);

void main() {
  setUp(() => SharedPreferences.setMockInitialValues(<String, Object>{}));

  _registerViaAndFixedModesTests();
  _registerPreviousAccountHidingTests();
  _registerLateResponseTests();
}

RecentRoute _parseViaAndFixedModesRoute() {
  return RecentRoute.fromJson({
    'request': {
      'origin': {'latitude': 37.5547, 'longitude': 126.9707, 'name': '서울역'},
      'destination': {
        'latitude': 37.4979,
        'longitude': 127.0276,
        'name': '강남역',
      },
      'via': [
        {
          'latitude': 37.52,
          'longitude': 126.92,
          'name': '여의도',
          'stay_minutes': 40,
        },
        {'latitude': 37.53, 'longitude': 126.95, 'name': '용산'},
      ],
      'segment_modes': ['transit', 'bike', 'walk'],
    },
    'searched_at': '2026-09-28T08:16:00Z',
  });
}

void _registerViaAndFixedModesTests() {
  test(
    'RecentRoute fromJson with via and fixed modes restores the request',
    () {
      final route = _parseViaAndFixedModesRoute();

      expect(route.request.origin.name, '서울역');
      expect(route.request.origin.latitude, 37.5547);
      expect(route.request.origin.longitude, 126.9707);
      expect(route.request.destination.name, '강남역');
      expect(route.request.destination.latitude, 37.4979);
      expect(route.request.destination.longitude, 127.0276);
      expect(route.request.via[0].name, '여의도');
      expect(route.request.via[1].name, '용산');
      expect(route.request.via[1].latitude, 37.53);
      expect(route.request.via[1].longitude, 126.95);
      expect(route.request.viaStayMinutes, [40, 0]);
      expect(route.request.segmentModes, [
        SegmentMode.transit,
        SegmentMode.bike,
        SegmentMode.walk,
      ]);
      expect(route.searchedAt, DateTime.utc(2026, 9, 28, 8, 16));
    },
  );
}

void _registerPreviousAccountHidingTests() {
  testWidgets('RecentRoutesSection with another account hides the previous '
      'account routes before the new ones load', (tester) async {
    await tester.pumpWidget(
      _buildSection(_Api(routes: [_makeRow('서울역', '강남역')])),
    );
    await tester.pumpAndSettle();
    await tester.pumpWidget(
      _buildSection(
        _Api(
          routes: [_makeRow('이태원', '홍대입구')],
          delay: const Duration(milliseconds: 300),
          token: 'other',
        ),
      ),
    );
    await tester.pump();

    expect(find.text('서울역 → 강남역'), findsNothing);

    await tester.pumpAndSettle(
      const Duration(milliseconds: 500),
    ); // 걸어 둔 조회를 끝낸다
  });
}

void _registerLateResponseTests() {
  testWidgets('RecentRoutesSection with another account ignores a late '
      'response for the previous account', (tester) async {
    await tester.pumpWidget(
      _buildSection(
        _Api(
          routes: [_makeRow('서울역', '강남역')],
          delay: const Duration(milliseconds: 300),
        ),
      ),
    );
    await tester.pump(); // 조회를 걸어 둔 채로
    await tester.pumpWidget(
      _buildSection(_Api(routes: [_makeRow('이태원', '홍대입구')], token: 'other')),
    );
    await tester.pumpAndSettle(const Duration(milliseconds: 500));

    expect(find.text('이태원 → 홍대입구'), findsOneWidget);
    expect(find.text('서울역 → 강남역'), findsNothing);
  });
}
