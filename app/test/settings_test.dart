import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/settings/settings_store.dart';
import 'package:shared_preferences/shared_preferences.dart';

class MemoryTokenStorage implements TokenStorage {
  String? token;

  @override
  Future<String?> read() async => token;

  @override
  Future<void> write(String value) async => token = value;

  @override
  Future<void> delete() async => token = null;
}

void main() {
  test('SettingsStore load with a legacy plaintext token moves it to secure storage', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{'token': 'LEGACY'});
    final tokens = MemoryTokenStorage();
    final saved = await SettingsStore(tokenStorage: tokens).load();

    expect(saved.token, 'LEGACY');
    expect(tokens.token, 'LEGACY');
    expect(
      (await SharedPreferences.getInstance()).containsKey('token'),
      isFalse,
    );
  });

  test('SettingsStore save with an in-range opacity restores it', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final store = SettingsStore(tokenStorage: MemoryTokenStorage());
    await store.save(
      const Settings(baseUrl: 'http://x', token: 't', overlayOpacity: 0.35),
    );

    expect((await store.load()).overlayOpacity, 0.35);
    expect(await SettingsStore.loadOverlayOpacity(), 0.35);
  });

  test(
    'SettingsStore save with an opacity above the touch limit stores 0.8',
    () async {
      SharedPreferences.setMockInitialValues(<String, Object>{});
      final store = SettingsStore(tokenStorage: MemoryTokenStorage());
      await store.save(
        const Settings(baseUrl: 'http://x', token: 't', overlayOpacity: 0.95),
      );

      expect(
        (await SharedPreferences.getInstance()).getDouble('overlay_opacity'),
        0.8,
      );
    },
  );

  test('SettingsStore load with a stored zero opacity returns 0.04', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{
      'overlay_opacity': 0.0,
    });
    final store = SettingsStore(tokenStorage: MemoryTokenStorage());

    expect((await store.load()).overlayOpacity, 0.04);
  });

  test('SettingsStore save with the two hour bike pass restores 120', () async {
    SharedPreferences.setMockInitialValues(<String, Object>{});
    final store = SettingsStore(tokenStorage: MemoryTokenStorage());
    await store.save(
      const Settings(baseUrl: 'http://x', token: 't', bikeLimitMinutes: 120),
    );

    expect((await store.load()).bikeLimitMinutes, 120);
  });

  test(
    'SettingsStore load with a stored bike limit of 90 returns 60',
    () async {
      SharedPreferences.setMockInitialValues(<String, Object>{
        'bike_limit_min': 90,
      });
      final store = SettingsStore(tokenStorage: MemoryTokenStorage());

      expect((await store.load()).bikeLimitMinutes, 60);
    },
  );
}
