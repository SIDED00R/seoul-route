import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/place/favorite_chips.dart';

http.Response _makeFavoritesResponse(String label) => http.Response(
  '{"favorites":[{"id":"1","kind":"custom","label":"$label",'
  '"place":{"name":"장소","address":"서울","latitude":37.53,"longitude":126.87}}]}',
  200,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

Widget _buildChips(String token) => MaterialApp(
  home: Scaffold(
    body: FavoriteChips(
      api: ApiClient(baseUrl: 'http://server', token: token),
      onPick: (_) {},
    ),
  ),
);

void main() {
  _registerPreviousAccountHidingTests();
  _registerLateResponseTests();
}

void _registerPreviousAccountHidingTests() {
  testWidgets('FavoriteChips with another account hides the previous account '
      'favorites before the new ones load', (tester) async {
    final second = Completer<http.Response>();
    await http.runWithClient(
      () async {
        await tester.pumpWidget(_buildChips('first'));
        await tester.pumpAndSettle();
        expect(find.text('첫 계정'), findsOneWidget);
        await tester.pumpWidget(_buildChips('second'));
        await tester.pump();

        expect(find.text('첫 계정'), findsNothing);

        second.complete(_makeFavoritesResponse('두 번째 계정')); // 요청 시간 제한 타이머를 끝낸다
        await tester.pumpAndSettle();
      },
      () => MockClient(
        (request) => request.headers['authorization'] == 'Bearer first'
            ? Future.value(_makeFavoritesResponse('첫 계정'))
            : second.future,
      ),
    );
  });
}

void _registerLateResponseTests() {
  testWidgets('FavoriteChips with another account ignores a late response for '
      'the previous account', (tester) async {
    final second = Completer<http.Response>();
    await http.runWithClient(
      () async {
        await tester.pumpWidget(_buildChips('second'));
        await tester.pump();
        await tester.pumpWidget(_buildChips('third'));
        await tester.pumpAndSettle();
        second.complete(_makeFavoritesResponse('두 번째 계정'));
        await tester.pumpAndSettle();

        expect(find.text('세 번째 계정'), findsOneWidget);
        expect(find.text('두 번째 계정'), findsNothing);
      },
      () => MockClient(
        (request) => request.headers['authorization'] == 'Bearer second'
            ? second.future
            : Future.value(_makeFavoritesResponse('세 번째 계정')),
      ),
    );
  });
}
