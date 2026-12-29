import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/plan/recent_route.dart';
import 'package:seoul_route/plan/recent_routes_section.dart';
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

  _registerPreviousAccountHidingTests();
  _registerLateResponseTests();
}

void _registerPreviousAccountHidingTests() {
  testWidgets('RecentRoutesSection with another account hides the previous '
      'account routes before the new ones load', (tester) async {
    await tester.pumpWidget(
      _buildSection(_Api(routes: [_makeRow('서울역', '강남역')])),
    );
    await tester.pumpAndSettle();
    expect(find.text('서울역 → 강남역'), findsOneWidget);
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
