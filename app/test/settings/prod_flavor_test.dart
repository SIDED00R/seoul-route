import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/build_environment.dart';
import 'package:seoul_route/settings/settings_store.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../support/memory_token_storage.dart';

// prod flavor 전용. BuildEnvironment.isProduction 은 빌드 상수라 이 파일만 따로 돌린다(기본 실행에서는 skip):
//   flutter test --flavor prod --dart-define=API_BASE_URL=http://prod.example:8081 test/settings/prod_flavor_test.dart
void main() {
  _registerBaseUrlTests();
  _registerTokenTests();
}

void _registerBaseUrlTests() {
  test(
    'SettingsStore load on prod returns the built-in server address',
    () async {
      SharedPreferences.setMockInitialValues(<String, Object>{
        'base_url': 'http://10.0.2.2:8082',
      });
      final settings = await SettingsStore(tokenStorage: MemoryTokenStorage())
          .load();

      expect(settings.baseUrl, 'http://prod.example:8081');
    },
    skip: !BuildEnvironment.isProduction,
  );
}

void _registerTokenTests() {
  test(
    'SettingsStore load on the first prod run discards leftover tokens',
    () async {
      SharedPreferences.setMockInitialValues(<String, Object>{
        'token': 'legacy-plain',
      });
      final storage = MemoryTokenStorage()..token = 'old-devtoken';

      final first = await SettingsStore(tokenStorage: storage).load();

      expect(first.token, '');
      expect(storage.token, isNull);
      expect(
        (await SharedPreferences.getInstance()).getString('token'),
        isNull,
      );
    },
    skip: !BuildEnvironment.isProduction,
  );

  test(
    'SettingsStore load after the first prod run keeps a token saved since',
    () async {
      SharedPreferences.setMockInitialValues(<String, Object>{});
      final store = SettingsStore(
        tokenStorage: MemoryTokenStorage()..token = 'old-devtoken',
      );
      await store.load();
      await store.save(
        const Settings(
          baseUrl: 'http://prod.example:8081',
          token: 'google-issued',
        ),
      );

      expect((await store.load()).token, 'google-issued');
    },
    skip: !BuildEnvironment.isProduction,
  );
}
