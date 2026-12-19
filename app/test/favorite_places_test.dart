import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/auth/login_expired_message.dart';
import 'package:seoul_route/place/favorite_places_screen.dart';
import 'package:seoul_route/route/plan_screen.dart';
import 'package:seoul_route/settings/settings_store.dart';

http.Response _favoritesResponse(String label) => http.Response(
  '{"favorites":[{"id":"1","kind":"custom","label":"$label",'
  '"place":{"name":"장소","address":"서울","latitude":37.53,"longitude":126.87}}]}',
  200,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

http.Response _makeUnauthorizedResponse() => http.Response(
  '{"error":"토큰 무효"}',
  401,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

Widget _planScreen(String token) => MaterialApp(
  home: PlanScreen(
    settings: Settings(baseUrl: 'http://server', token: token),
    api: ApiClient(baseUrl: 'http://server', token: token),
  ),
);

void main() {
  _registerPreviousAccountHidingTests();
  _registerLateResponseTests();
  _registerDeleteTests();
  _registerLoadLoginExpiredTests();
  _registerSaveLoginExpiredTests();
  _registerDeleteLoginExpiredTests();
}

void _registerPreviousAccountHidingTests() {
  testWidgets('PlanScreen with another account hides the previous account '
      'favorites before the new ones load', (tester) async {
    final second = Completer<http.Response>();
    await http.runWithClient(
      () async {
        await tester.pumpWidget(_planScreen('first'));
        await tester.pumpAndSettle();
        await tester.pumpWidget(_planScreen('second'));
        await tester.pump();

        expect(find.text('첫 계정'), findsNothing);

        second.complete(_favoritesResponse('두 번째 계정')); // 요청 시간 제한 타이머를 끝낸다
        await tester.pumpAndSettle();
      },
      () => MockClient(
        (request) => request.headers['authorization'] == 'Bearer first'
            ? Future.value(_favoritesResponse('첫 계정'))
            : second.future,
      ),
    );
  });
}

void _registerLateResponseTests() {
  testWidgets('PlanScreen with another account ignores a late response for '
      'the previous account', (tester) async {
    final second = Completer<http.Response>();
    await http.runWithClient(
      () async {
        await tester.pumpWidget(_planScreen('second'));
        await tester.pump();
        await tester.pumpWidget(_planScreen('third'));
        await tester.pumpAndSettle();
        second.complete(_favoritesResponse('두 번째 계정'));
        await tester.pumpAndSettle();

        expect(find.text('세 번째 계정'), findsOneWidget);
        expect(find.text('두 번째 계정'), findsNothing);
      },
      () => MockClient(
        (request) => request.headers['authorization'] == 'Bearer second'
            ? second.future
            : Future.value(_favoritesResponse('세 번째 계정')),
      ),
    );
  });
}

void _registerDeleteTests() {
  testWidgets('FavoritePlacesScreen delete while the request is pending '
      'sends one delete and blocks edit and delete', (tester) async {
    final deleted = Completer<http.Response>();
    final deleteRequests = <String>[];
    await http.runWithClient(
      () async {
        await tester.pumpWidget(
          MaterialApp(
            home: FavoritePlacesScreen(
              api: ApiClient(baseUrl: 'http://server', token: 'token'),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.byTooltip('삭제'));
        await tester.pumpAndSettle();
        await tester.tap(find.widgetWithText(FilledButton, '삭제'));
        await tester.pump();

        final deleteButton = find.ancestor(
          of: find.byIcon(Icons.delete_outline),
          matching: find.byType(IconButton),
        );
        expect(tester.widget<IconButton>(deleteButton).onPressed, isNull);
        expect(tester.widget<ListTile>(find.byType(ListTile)).onTap, isNull);
        expect(deleteRequests, ['/users/me/favorites/1']);

        deleted.complete(http.Response('', 204)); // 요청 시간 제한 타이머를 끝낸다
        await tester.pumpAndSettle();
      },
      () => MockClient((request) {
        if (request.method == 'DELETE') {
          deleteRequests.add(request.url.path);
          return deleted.future;
        }
        return Future.value(_favoritesResponse('삭제 대상'));
      }),
    );
  });
}

void _registerLoadLoginExpiredTests() {
  testWidgets('PlanScreen favorites answered with 401 show the login expired '
      'message', (tester) async {
    await http.runWithClient(() async {
      await tester.pumpWidget(_planScreen('token'));
      await tester.pumpAndSettle();
    }, () => MockClient((_) async => _makeUnauthorizedResponse()));

    expect(find.text(loginExpiredMessage), findsOneWidget);
  });

  testWidgets('FavoritePlacesScreen load answered with 401 shows the login '
      'expired message', (tester) async {
    await http.runWithClient(() async {
      await tester.pumpWidget(
        MaterialApp(
          home: FavoritePlacesScreen(
            api: ApiClient(baseUrl: 'http://server', token: 'token'),
          ),
        ),
      );
      await tester.pumpAndSettle();
    }, () => MockClient((_) async => _makeUnauthorizedResponse()));

    expect(find.text(loginExpiredMessage), findsOneWidget);
  });
}

void _registerSaveLoginExpiredTests() {
  testWidgets('FavoritePlacesScreen save answered with 401 shows the login '
      'expired message', (tester) async {
    await http.runWithClient(
      () async {
        await tester.pumpWidget(
          MaterialApp(
            home: FavoritePlacesScreen(
              api: ApiClient(baseUrl: 'http://server', token: 'token'),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.text('편집 대상'));
        await tester.pumpAndSettle();
        await tester.tap(find.widgetWithText(FilledButton, '저장'));
        await tester.pumpAndSettle();
      },
      () => MockClient(
        (request) async => request.method == 'PUT'
            ? _makeUnauthorizedResponse()
            : _favoritesResponse('편집 대상'),
      ),
    );

    expect(find.text(loginExpiredMessage), findsOneWidget);
  });
}

void _registerDeleteLoginExpiredTests() {
  testWidgets('FavoritePlacesScreen delete answered with 401 shows the login '
      'expired message', (tester) async {
    await http.runWithClient(
      () async {
        await tester.pumpWidget(
          MaterialApp(
            home: FavoritePlacesScreen(
              api: ApiClient(baseUrl: 'http://server', token: 'token'),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.byTooltip('삭제'));
        await tester.pumpAndSettle();
        await tester.tap(find.widgetWithText(FilledButton, '삭제'));
        await tester.pumpAndSettle();
      },
      () => MockClient(
        (request) async => request.method == 'DELETE'
            ? _makeUnauthorizedResponse()
            : _favoritesResponse('삭제 대상'),
      ),
    );

    expect(find.text(loginExpiredMessage), findsOneWidget);
  });
}
