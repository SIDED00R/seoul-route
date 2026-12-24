import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/home_screen.dart';
import 'package:seoul_route/settings/settings_screen.dart';
import 'package:seoul_route/settings/settings_store.dart';
import 'package:seoul_route/theme/app_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'support/memory_token_storage.dart';

const _responseBody = '{"user_id":"u","favorites":[],"routes":[]}';

Future<void> _getMe(MemoryTokenStorage storage, Map<String, String> headers) =>
    http.runWithClient(
      () => ApiClient(
        baseUrl: 'http://server',
        token: 'OLD',
        tokenStorage: storage,
      ).fetchMe(),
      () => MockClient(
        (_) async => http.Response('{"user_id":"u"}', 200, headers: headers),
      ),
    );

/// 연장 토큰 NEW 를 헤더에 실은 응답.
http.Response _makeRenewedResponse() =>
    http.Response(_responseBody, 200, headers: {'renewed-token': 'NEW'});

/// 최근 경로가 하나 있는 응답.
http.Response _makeRecentRoutesResponse() => http.Response(
  '{"routes":[{"request":{'
  '"origin":{"latitude":37.5547,"longitude":126.9707,"name":"서울역"},'
  '"destination":{"latitude":37.4979,"longitude":127.0276,"name":"강남역"}},'
  '"searched_at":"2026-09-28T08:16:00Z"}]}',
  200,
  headers: const {'content-type': 'application/json; charset=utf-8'},
);

/// 토큰 OLD 로 열린 홈. 위치는 받지 않고 남은 안내도 없다.
Widget _buildHome(MemoryTokenStorage storage) => MaterialApp(
  home: HomeScreen(
    settings: const Settings(baseUrl: 'http://server', token: 'OLD'),
    locateOnOpen: null,
    settingsStore: SettingsStore(tokenStorage: storage),
    restore: (_) async => false,
  ),
);

Future<void> _tap(WidgetTester tester, Finder button) async {
  await tester.tap(button);
  await tester.pumpAndSettle();
}

/// 설정 화면 아래쪽에 있어 아직 그려지지 않았을 수 있는 버튼을 목록을 내려 찾은 뒤 누른다.
Future<void> _tapSettingsButton(WidgetTester tester, String label) async {
  await tester.scrollUntilVisible(
    find.text(label),
    200,
    scrollable: find.byType(Scrollable).first,
  );
  await _tap(tester, find.text(label));
}

/// 연장 전 토큰 OLD 를 들고 있고, 쓰기는 보안 저장소 오류로 실패하는 저장소.
final class _FailingTokenStorage implements TokenStorage {
  @override
  Future<String?> read() async => 'OLD';

  @override
  Future<void> write(String token) async =>
      throw PlatformException(code: 'keystore');

  @override
  Future<void> delete() async {}
}

void main() {
  setUp(() => SharedPreferences.setMockInitialValues(<String, Object>{}));

  _registerTokenStorageTests();
  _registerNewTokenRequestTests();
  _registerTileHeaderTests();
  _registerHomeRenewalTests();
  _registerConnectionCheckSaveTests();
  _registerPastedTokenTests();
  _registerOtherTokenSavedTests();
  _registerRenewedTokenSaveTests();
  _registerHomeTokenChangeTests();
}

void _registerTokenStorageTests() {
  test(
    'ApiClient response with a renewed token header stores the new token',
    () async {
      final storage = MemoryTokenStorage()..token = 'OLD';
      await _getMe(storage, {'renewed-token': 'NEW'});

      expect(storage.token, 'NEW');
    },
  );
}

void _registerNewTokenRequestTests() {
  test(
    'ApiClient request after a renewed token header sends the new token',
    () async {
      final authorizations = <String?>[];
      final api = ApiClient(
        baseUrl: 'http://server',
        token: 'OLD',
        tokenStorage: MemoryTokenStorage(),
      );
      await http.runWithClient(
        () async {
          await api.fetchMe();
          await api.fetchMe();
        },
        () => MockClient((request) async {
          authorizations.add(request.headers['authorization']);
          return _makeRenewedResponse();
        }),
      );

      expect(authorizations, ['Bearer OLD', 'Bearer NEW']);
    },
  );
}

void _registerTileHeaderTests() {
  test(
    'ApiClient tile headers taken before a renewal send the new token',
    () async {
      final api = ApiClient(
        baseUrl: 'http://server',
        token: 'OLD',
        tokenStorage: MemoryTokenStorage(),
      );
      final tileHeaders = api.tileHeaders;
      await http.runWithClient(
        api.fetchMe,
        () => MockClient((_) async => _makeRenewedResponse()),
      );

      expect(tileHeaders['Authorization'], 'Bearer NEW');
    },
  );
}

void _registerHomeRenewalTests() {
  testWidgets('HomeScreen after a renewal in the plan screen loads recent '
      'routes with the new token', (tester) async {
    final recentAuthorizations = <String?>[];
    await http.runWithClient(
      () async {
        await tester.pumpWidget(_buildHome(MemoryTokenStorage()));
        await tester.pumpAndSettle();
        await _tap(tester, find.text('서울역 → 강남역'));
        await _tap(tester, find.byType(BackButton));
      },
      () => MockClient((request) async {
        if (request.url.path == '/routes/plan') return _makeRenewedResponse();
        if (request.url.path != '/routes/recent') {
          return http.Response(_responseBody, 200);
        }
        recentAuthorizations.add(request.headers['authorization']);
        return _makeRecentRoutesResponse();
      }),
    );

    expect(recentAuthorizations, ['Bearer OLD', 'Bearer NEW']);
  });

  // 저장한 뒤의 저장소로는 확인할 수 없다. 옛 토큰을 저장하면 홈이 계정이 바뀐 것으로 보고 목록을 다시 불러오는데,
  // 이 가짜 서버는 그 요청에도 토큰을 연장해 저장소가 NEW 로 돌아오기 때문이다. 그래서 저장할 값인 토큰 칸을 본다.
  testWidgets('HomeScreen settings opened after a renewal hold the new token '
      'to save', (tester) async {
    await http.runWithClient(() async {
      await tester.pumpWidget(_buildHome(MemoryTokenStorage()));
      await tester.pumpAndSettle();
      await _tap(tester, find.byIcon(AppIcons.settings));
    }, () => MockClient((_) async => _makeRenewedResponse()));

    expect(find.text('NEW'), findsOneWidget);
  });
}

void _registerConnectionCheckSaveTests() {
  testWidgets('SettingsScreen saved after a connection check that renewed '
      'the token keeps the new token', (tester) async {
    final storage = MemoryTokenStorage()..token = 'OLD';
    await http.runWithClient(
      () async {
        await tester.pumpWidget(_buildHome(storage));
        await tester.pumpAndSettle();
        await _tap(tester, find.byIcon(AppIcons.settings));
        await _tapSettingsButton(tester, '연결 확인');
        await _tapSettingsButton(tester, '저장');
      },
      () => MockClient(
        (request) async => request.url.path == '/users/me'
            ? _makeRenewedResponse()
            : http.Response(_responseBody, 200),
      ),
    );

    expect(storage.token, 'NEW');
  });
}

void _registerPastedTokenTests() {
  testWidgets('SettingsScreen connection check that renewed a pasted token '
      'puts the new token only in the token field', (tester) async {
    final storage = MemoryTokenStorage()..token = 'OLD';
    await http.runWithClient(() async {
      await tester.pumpWidget(
        MaterialApp(
          home: SettingsScreen(
            initial: const Settings(baseUrl: 'http://server', token: 'OLD'),
            settingsStore: SettingsStore(tokenStorage: storage),
          ),
        ),
      );
      await tester.enterText(find.text('OLD'), 'OTHER');
      await _tapSettingsButton(tester, '연결 확인');
    }, () => MockClient((_) async => _makeRenewedResponse()));

    // 버튼까지 내려가며 화면 밖으로 나간 토큰 칸으로 돌아온다.
    await tester.dragUntilVisible(
      find.text('NEW'),
      find.byType(ListView),
      const Offset(0, 100),
    );
    expect(find.text('NEW'), findsOneWidget);
    expect(storage.token, 'OLD');
  });
}

void _registerOtherTokenSavedTests() {
  test('ApiClient renewal arriving after another token was saved keeps the '
      'saved token', () async {
    final storage = MemoryTokenStorage()..token = 'OLD';
    final response = Completer<http.Response>();
    final api = ApiClient(
      baseUrl: 'http://server',
      token: 'OLD',
      tokenStorage: storage,
    );
    final request = http.runWithClient(
      api.fetchMe,
      () => MockClient((_) => response.future),
    );
    await SettingsStore(tokenStorage: storage)
        .save(const Settings(baseUrl: 'http://server', token: 'OTHER'));
    response.complete(_makeRenewedResponse());
    await request;

    expect(storage.token, 'OTHER');
  });
}

void _registerRenewedTokenSaveTests() {
  test('ApiClient renewals one after another store the latest token', () async {
    final storage = MemoryTokenStorage()..token = 'OLD';
    final api = ApiClient(
      baseUrl: 'http://server',
      token: 'OLD',
      tokenStorage: storage,
    );
    final responses = [
      http.Response(_responseBody, 200, headers: {'renewed-token': 'NEW1'}),
      http.Response(_responseBody, 200, headers: {'renewed-token': 'NEW2'}),
    ];
    await http.runWithClient(() async {
      await api.fetchMe();
      await api.fetchMe();
    }, () => MockClient((_) async => responses.removeAt(0)));

    expect(storage.token, 'NEW2');
  });

  test('ApiClient response whose renewed token fails to save still returns '
      'the body', () async {
    final api = ApiClient(
      baseUrl: 'http://server',
      token: 'OLD',
      tokenStorage: _FailingTokenStorage(),
    );
    final me = await http.runWithClient(
      api.fetchMe,
      () => MockClient((_) async => _makeRenewedResponse()),
    );

    expect(me['user_id'], 'u');
  });
}

void _registerHomeTokenChangeTests() {
  testWidgets('HomeScreen settings saved with another token load recent '
      'routes with that token', (tester) async {
    final recentAuthorizations = <String?>[];
    await http.runWithClient(
      () async {
        await tester.pumpWidget(
          _buildHome(MemoryTokenStorage()..token = 'OLD'),
        );
        await tester.pumpAndSettle();
        await _tap(tester, find.byIcon(AppIcons.settings));
        await tester.enterText(find.text('OLD'), 'OTHER');
        await _tapSettingsButton(tester, '저장');
      },
      () => MockClient((request) async {
        if (request.url.path == '/routes/recent') {
          recentAuthorizations.add(request.headers['authorization']);
        }
        return http.Response(_responseBody, 200);
      }),
    );

    expect(recentAuthorizations.last, 'Bearer OTHER');
  });
}
