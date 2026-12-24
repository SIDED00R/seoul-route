import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../build_environment.dart';

// 서버 주소는 SharedPreferences에(prod flavor 는 빌드에 박힌 BuildEnvironment.fixedBaseUrl 만 쓴다), Google 로그인 또는 devtoken으로
// 발급한 JWT는 보안 저장소에 둔다.
class Settings {
  const Settings({
    required this.baseUrl,
    required this.token,
    this.voiceGuide = true,
    this.voiceId = '',
    this.overlayGuide = false,
    this.overlayOpacity = _defaultOverlayOpacity,
    this.bikeLimitMinutes = _defaultBikeLimitMinutes,
  });

  final String baseUrl;
  final String token;
  final bool voiceGuide; // 안내 중 음성 안내를 읽을지
  final String voiceId; // 안내를 읽는 목소리(GuideVoice.id). 비어 있으면 폰 기본 음성
  final bool overlayGuide; // 다른 앱을 쓰는 동안 터치 통과 미니 지도를 띄울지
  // 미니 지도 창의 불투명도(0 투명 ~ 1 불투명). Android 12+ 는 다른 앱을 가리는 창이 0.8 을 넘으면 뒤 앱 터치를
  // 막으므로 네이티브가 기기 상한(maximumObscuringOpacityForTouch)으로 한 번 더 자른다.
  final double overlayOpacity;
  // 따릉이 이용권의 대여 1회 한도(분). 60 = 1시간권, 120 = 2시간권. 경로 요청 bike_limit_minutes 로 보낸다.
  final int bikeLimitMinutes;

  static const _defaultBikeLimitMinutes = 60;
  static const bikeLimitChoices = [60, 120];

  // 화면은 5~100% 로 보여 주고 내부 알파는 0.04~0.8 이다(100% = 0.8 = Android 터치 차단 상한). 기본 50% = 0.4.
  static const _defaultOverlayOpacity = 0.4;
  static const _minOverlayOpacity = 0.04;
  static const _maxOverlayOpacity = 0.8;
  static const minOverlayPercent = 5;

  /// 알파 → 화면 퍼센트(0.8 을 100 으로).
  static int toOverlayPercent(double alpha) =>
      (alpha / _maxOverlayOpacity * 100).round();

  /// 화면 퍼센트 → 알파.
  static double toOverlayAlpha(num percent) =>
      percent / 100 * _maxOverlayOpacity;

  // dev flavor 는 서버 주소를 비워 두고 사용자가 넣게 한다. 비어 있으면 홈이 "먼저 설정하세요"를 띄운다.
  static const _defaultBaseUrl = '';

  bool get ready => baseUrl.isNotEmpty && token.isNotEmpty;

  /// 토큰만 바꾼 설정. 서버가 연장한 토큰을 설정 화면에 넘길 때 쓴다.
  Settings copyWithToken(String token) => Settings(
    baseUrl: baseUrl,
    token: token,
    voiceGuide: voiceGuide,
    voiceId: voiceId,
    overlayGuide: overlayGuide,
    overlayOpacity: overlayOpacity,
    bikeLimitMinutes: bikeLimitMinutes,
  );
}

/// 서버 주소 정규화. 끝의 `/` 를 지운다. 저장·세션 양쪽이 이 함수를 쓴다.
String normalizeBaseUrl(String url) =>
    url.trim().replaceAll(RegExp(r'/+$'), '');

class SettingsStore {
  const SettingsStore({this.tokenStorage = const SecureTokenStorage()});

  static const _baseUrlKey = 'base_url';
  static const _legacyTokenKey = 'token';
  static const _voiceGuideKey = 'voice_guide';
  static const _voiceIdKey = 'voice_id';
  static const _overlayGuideKey = 'overlay_guide';
  static const _overlayOpacityKey = 'overlay_opacity';
  static const _bikeLimitMinutesKey = 'bike_limit_minutes';
  static const _legacyBikeLimitKey = 'bike_limit_min';
  static const _productionTokenPurgedKey =
      'prod_token_purged'; // prod 첫 실행 토큰 폐기를 한 번만 하기 위한 표시
  final TokenStorage tokenStorage;

  Future<Settings> load() async {
    final preferences = await SharedPreferences.getInstance();
    var token = await tokenStorage.read();
    final legacyToken = preferences.getString(_legacyTokenKey);
    if ((token == null || token.isEmpty) &&
        legacyToken != null &&
        legacyToken.isNotEmpty) {
      await tokenStorage.write(legacyToken);
      token = legacyToken;
    }
    if (legacyToken != null) await preferences.remove(_legacyTokenKey);
    // prod 첫 실행 1회: flavor 가 없던 시절의 앱이 같은 패키지에 남긴 토큰(붙여 넣은 devtoken 일 수 있다)을 버린다.
    // prod 는 Google 로그인만 허용하므로 출처를 모르는 토큰은 쓰지 않는다. 홈이 "먼저 설정하세요" 를 띄워 재로그인을 이끈다.
    // 레거시 평문 토큰 수입(위) 뒤에 둬야 지운 직후 되살아나지 않는다.
    if (BuildEnvironment.isProduction &&
        !(preferences.getBool(_productionTokenPurgedKey) ?? false)) {
      await tokenStorage.delete();
      token = null;
      await preferences.setBool(_productionTokenPurgedKey, true);
    }
    await _moveLegacyBikeLimit(preferences);
    return Settings(
      // prod 는 저장값을 무시하고 빌드에 박힌 주소만 쓴다(설정 화면에서도 못 바꾼다).
      baseUrl: BuildEnvironment.isProduction
          ? BuildEnvironment.fixedBaseUrl
          : (preferences.getString(_baseUrlKey) ?? Settings._defaultBaseUrl),
      token: token ?? '',
      voiceGuide: preferences.getBool(_voiceGuideKey) ?? true,
      voiceId: preferences.getString(_voiceIdKey) ?? '',
      overlayGuide: preferences.getBool(_overlayGuideKey) ?? false,
      overlayOpacity: _clampOpacity(preferences.getDouble(_overlayOpacityKey)),
      bikeLimitMinutes: _normalizeBikeLimit(
        preferences.getInt(_bikeLimitMinutesKey),
      ),
    );
  }

  /// 옛 키에 남은 따릉이 한도를 새 키로 옮기고 옛 키를 지운다. 새 키에 값이 있으면 그 값을 둔다.
  static Future<void> _moveLegacyBikeLimit(
    SharedPreferences preferences,
  ) async {
    final legacy = preferences.getInt(_legacyBikeLimitKey);
    if (legacy == null) return;
    if (!preferences.containsKey(_bikeLimitMinutesKey)) {
      await preferences.setInt(_bikeLimitMinutesKey, legacy);
    }
    await preferences.remove(_legacyBikeLimitKey);
  }

  static int _normalizeBikeLimit(int? value) =>
      Settings.bikeLimitChoices.contains(value)
      ? value!
      : Settings._defaultBikeLimitMinutes;

  static double _clampOpacity(double? value) =>
      (value ?? Settings._defaultOverlayOpacity).clamp(
        Settings._minOverlayOpacity,
        Settings._maxOverlayOpacity,
      );

  /// 미니 지도 불투명도만 저장한다(안내 중 미니 지도 손잡이 슬라이더에서 바꾼 값). 범위 밖은 자른다.
  static Future<void> saveOverlayOpacity(double value) async {
    try {
      await (await SharedPreferences.getInstance()).setDouble(
        _overlayOpacityKey,
        _clampOpacity(value),
      );
    } catch (_) {
      // 저장 실패는 이번 안내에만 영향(미니 지도에는 이미 반영됨)
    }
  }

  /// 미니 지도 불투명도만 읽는다(안내 세션이 오버레이를 켤 때). 못 읽으면 기본값.
  static Future<double> loadOverlayOpacity() async {
    try {
      return _clampOpacity(
        (await SharedPreferences.getInstance()).getDouble(_overlayOpacityKey),
      );
    } catch (_) {
      return Settings._defaultOverlayOpacity;
    }
  }

  /// 음성 안내 설정만 읽는다. 안내 화면이 토큰·주소 없이 이 값만 필요할 때 쓴다. 못 읽으면 켜진 것으로 본다.
  static Future<bool> loadVoiceGuide() async {
    try {
      return (await SharedPreferences.getInstance()).getBool(_voiceGuideKey) ??
          true;
    } catch (_) {
      return true;
    }
  }

  /// 안내를 읽는 목소리만 읽는다. 못 읽으면 폰 기본 음성이다.
  static Future<String> loadVoiceId() async {
    try {
      return (await SharedPreferences.getInstance()).getString(_voiceIdKey) ??
          '';
    } catch (e) {
      if (kDebugMode) debugPrint('voice id read failed: $e');
      return '';
    }
  }

  static Future<bool> loadOverlayGuide() async {
    try {
      return (await SharedPreferences.getInstance()).getBool(
            _overlayGuideKey,
          ) ??
          false;
    } catch (_) {
      return false;
    }
  }

  Future<void> save(Settings settings) async {
    final preferences = await SharedPreferences.getInstance();
    await preferences.setString(
      _baseUrlKey,
      normalizeBaseUrl(settings.baseUrl),
    );
    await preferences.setBool(_voiceGuideKey, settings.voiceGuide);
    await preferences.setString(_voiceIdKey, settings.voiceId);
    await preferences.setBool(_overlayGuideKey, settings.overlayGuide);
    await preferences.setDouble(
      _overlayOpacityKey,
      _clampOpacity(settings.overlayOpacity),
    );
    await preferences.setInt(
      _bikeLimitMinutesKey,
      _normalizeBikeLimit(settings.bikeLimitMinutes),
    );
    final token = settings.token.trim();
    if (token.isEmpty) {
      await tokenStorage.delete();
    } else {
      await tokenStorage.write(token);
    }
    await preferences.remove(_legacyTokenKey);
  }
}

abstract interface class TokenStorage {
  Future<String?> read();
  Future<void> write(String token);
  Future<void> delete();
}

/// Android에서는 Keystore로 감싼 키와 AES-GCM으로 JWT를 암호화한다.
final class SecureTokenStorage implements TokenStorage {
  const SecureTokenStorage();

  static const _key = 'jwt';
  static const _storage = FlutterSecureStorage(aOptions: AndroidOptions());

  @override
  Future<String?> read() => _storage.read(key: _key);

  @override
  Future<void> write(String token) => _storage.write(key: _key, value: token);

  @override
  Future<void> delete() => _storage.delete(key: _key);
}
