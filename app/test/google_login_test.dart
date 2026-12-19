import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/auth/google_login.dart';
import 'package:seoul_route/settings/settings_screen.dart';
import 'package:seoul_route/settings/settings_store.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'settings_test.dart' show MemoryTokenStorage;

/// 토큰 OLD 로 설정 화면을 열고 Google 로그인 버튼을 누른다. 로그인 결과는 [login] 이 정한다.
Future<void> _openAndLogin(
  WidgetTester tester,
  Future<LoginResult?> Function() login,
  SettingsStore settingsStore,
) async {
  await tester.pumpWidget(
    MaterialApp(
      home: Builder(
        builder: (buttonContext) => ElevatedButton(
          onPressed: () => Navigator.push<Settings>(
            buttonContext,
            MaterialPageRoute(
              builder: (_) => SettingsScreen(
                initial: const Settings(
                  baseUrl: 'http://10.0.2.2:8081',
                  token: 'OLD',
                ),
                login: (_) => login(),
                settingsStore: settingsStore,
              ),
            ),
          ),
          child: const Text('open'),
        ),
      ),
    ),
  );
  await tester.tap(find.text('open'));
  await tester.pumpAndSettle();
  await tester.tap(find.text('Google 계정으로 로그인'));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('SettingsScreen login with an issued token stores the token', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final storage = MemoryTokenStorage()..token = 'OLD';
    await _openAndLogin(
      tester,
      () async => const LoginResult(token: 'NEWJWT'),
      SettingsStore(tokenStorage: storage),
    );

    expect(storage.token, 'NEWJWT');
  });

  testWidgets('SettingsScreen login when cancelled keeps the stored token', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final storage = MemoryTokenStorage()..token = 'OLD';
    await _openAndLogin(
      tester,
      () async => null,
      SettingsStore(tokenStorage: storage),
    );

    expect(storage.token, 'OLD');
  });
}
