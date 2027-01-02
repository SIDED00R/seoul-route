import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/plan/recent_destination.dart';
import 'package:seoul_route/plan/recent_destinations_section.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// 이름이 destination 인 최근 목적지 하나를 돌려주는 서버.
class _Api extends ApiClient {
  _Api({
    required this.destination,
    this.delay = Duration.zero,
    super.token = 't',
  }) : super(baseUrl: 'http://x');

  final String destination;
  final Duration delay;

  @override
  Future<List<RecentDestination>> fetchRecentDestinations() async {
    if (delay > Duration.zero) await Future<void>.delayed(delay);
    return [RecentDestination.fromJson(_makeRow(destination))];
  }
}

Map<String, dynamic> _makeRow(String destination) => {
  'request': {
    'origin': {'latitude': 37.5547, 'longitude': 126.9707, 'name': '서울역'},
    'destination': {
      'latitude': 37.4979,
      'longitude': 127.0276,
      'name': destination,
    },
  },
  'searched_at': '2026-09-28T08:16:00Z',
};

Widget _buildSection(_Api api) => MaterialApp(
  home: Scaffold(
    body: RecentDestinationsSection(api: api, onPick: (_) {}),
  ),
);

void main() {
  setUp(() => SharedPreferences.setMockInitialValues(<String, Object>{}));

  _registerPreviousAccountHidingTests();
  _registerLateResponseTests();
}

void _registerPreviousAccountHidingTests() {
  testWidgets('RecentDestinationsSection with another account hides the '
      'previous account destinations before the new ones load', (tester) async {
    await tester.pumpWidget(_buildSection(_Api(destination: '강남역')));
    await tester.pumpAndSettle();
    expect(find.text('강남역'), findsOneWidget);
    await tester.pumpWidget(
      _buildSection(
        _Api(
          destination: '홍대입구',
          delay: const Duration(milliseconds: 300),
          token: 'other',
        ),
      ),
    );
    await tester.pump();

    expect(find.text('강남역'), findsNothing);

    await tester.pumpAndSettle(
      const Duration(milliseconds: 500),
    ); // 걸어 둔 조회를 끝낸다
  });
}

void _registerLateResponseTests() {
  testWidgets('RecentDestinationsSection with another account ignores a late '
      'response for the previous account', (tester) async {
    await tester.pumpWidget(
      _buildSection(
        _Api(destination: '강남역', delay: const Duration(milliseconds: 300)),
      ),
    );
    await tester.pump(); // 조회를 걸어 둔 채로
    await tester.pumpWidget(
      _buildSection(_Api(destination: '홍대입구', token: 'other')),
    );
    await tester.pumpAndSettle(const Duration(milliseconds: 500));

    expect(find.text('홍대입구'), findsOneWidget);
    expect(find.text('강남역'), findsNothing);
  });
}
