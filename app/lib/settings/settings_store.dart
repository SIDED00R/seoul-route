import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../env.dart';

// 서버 주소는 SharedPreferences에(prod flavor 는 빌드에 박힌 Env.fixedBaseUrl 만 쓴다), Google 로그인 또는 devtoken으로
// 발급한 JWT는 보안 저장소에 둔다.
class Settings {
  const Settings({
    required this.baseUrl,
    required this.token,
    this.voiceGuide = true,
    this.overlayGuide = false,
    this.overlayOpacity = defaultOverlayOpacity,
    this.bikeLimitMinutes = defaultBikeLimitMinutes,
  });

  final String baseUrl;
  final String token;
  final bool voiceGuide; // 안내 중 음성 안내를 읽을지
  final bool overlayGuide; // 다른 앱을 쓰는 동안 터치 통과 미니 지도를 띄울지
  // 미니 지도 창의 불투명도(0 투명 ~ 1 불투명). Android 12+ 는 다른 앱을 가리는 창이 0.8 을 넘으면 뒤 앱 터치를
  // 막으므로 네이티브가 기기 상한(maximumObscuringOpacityForTouch)으로 한 번 더 자른다.
  final double overlayOpacity;
  // 따릉이 이용권의 대여 1회 한도(분). 60 = 1시간권, 120 = 2시간권. 경로 요청 bike_limit_minutes 로 보낸다.
  final int bikeLimitMinutes;

  static const defaultBikeLimitMinutes = 60;
  static const bikeLimitChoices = [60, 120];

  // 화면은 5~100% 로 보여 주고 내부 알파는 0.04~0.8 이다(100% = 0.8 = Android 터치 차단 상한). 기본 50% = 0.4.
  static const defaultOverlayOpacity = 0.4;
  static const minOverlayOpacity = 0.04;
  static const maxOverlayOpacity = 0.8;
  static const minOverlayPercent = 5;

  /// 알파 → 화면 퍼센트(0.8 을 100 으로).
  static int overlayPercentOf(double alpha) =>
      (alpha / maxOverlayOpacity * 100).round();

  /// 화면 퍼센트 → 알파.
  static double overlayAlphaOf(num percent) =>
      percent / 100 * maxOverlayOpacity;

  // dev flavor 는 서버 주소를 비워 두고 사용자가 넣게 한다. 비어 있으면 홈이 "먼저 설정하세요"를 띄운다.
  static const defaultBaseUrl = '';

  bool get ready => baseUrl.isNotEmpty && token.isNotEmpty;
}

/// 서버 주소 정규화. 끝의 `/` 를 지운다. 저장·세션 양쪽이 이 함수를 쓴다.
String normalizeBaseUrl(String s) => s.trim().replaceAll(RegExp(r'/+$'), '');

class SettingsStore {
  const SettingsStore({this.tokenStorage = const SecureTokenStorage()});

  static const _kBaseUrl = 'base_url';
  static const _kLegacyToken = 'token';
  static const _kVoiceGuide = 'voice_guide';
  static const _kOverlayGuide = 'overlay_guide';
  static const _kOverlayOpacity = 'overlay_opacity';
  static const _kBikeLimitMinutes = 'bike_limit_minutes';
  static const _kLegacyBikeLimit = 'bike_limit_min';
  static const _kProdTokenPurged =
      'prod_token_purged'; // prod 첫 실행 토큰 폐기를 한 번만 하기 위한 표시
  final TokenStorage tokenStorage;

  Future<Settings> load() async {
    final p = await SharedPreferences.getInstance();
    var token = await tokenStorage.read();
    final legacyToken = p.getString(_kLegacyToken);
    if ((token == null || token.isEmpty) &&
        legacyToken != null &&
        legacyToken.isNotEmpty) {
      await tokenStorage.write(legacyToken);
      token = legacyToken;
    }
    if (legacyToken != null) await p.remove(_kLegacyToken);
    // prod 첫 실행 1회: flavor 가 없던 시절의 앱이 같은 패키지에 남긴 토큰(붙여 넣은 devtoken 일 수 있다)을 버린다.
    // prod 는 Google 로그인만 허용하므로 출처를 모르는 토큰은 쓰지 않는다. 홈이 "먼저 설정하세요" 를 띄워 재로그인을 이끈다.
    // 레거시 평문 토큰 수입(위) 뒤에 둬야 지운 직후 되살아나지 않는다.
    if (Env.isProd && !(p.getBool(_kProdTokenPurged) ?? false)) {
      await tokenStorage.delete();
      token = null;
      await p.setBool(_kProdTokenPurged, true);
    }
    await _moveLegacyBikeLimit(p);
    return Settings(
      // prod 는 저장값을 무시하고 빌드에 박힌 주소만 쓴다(설정 화면에서도 못 바꾼다).
      baseUrl: Env.isProd
          ? Env.fixedBaseUrl
          : (p.getString(_kBaseUrl) ?? Settings.defaultBaseUrl),
      token: token ?? '',
      voiceGuide: p.getBool(_kVoiceGuide) ?? true,
      overlayGuide: p.getBool(_kOverlayGuide) ?? false,
      overlayOpacity: _clampOpacity(p.getDouble(_kOverlayOpacity)),
      bikeLimitMinutes: _bikeLimit(p.getInt(_kBikeLimitMinutes)),
    );
  }

  /// 옛 키에 남은 따릉이 한도를 새 키로 옮기고 옛 키를 지운다. 새 키에 값이 있으면 그 값을 둔다.
  static Future<void> _moveLegacyBikeLimit(SharedPreferences p) async {
    final legacy = p.getInt(_kLegacyBikeLimit);
    if (legacy == null) return;
    if (!p.containsKey(_kBikeLimitMinutes)) {
      await p.setInt(_kBikeLimitMinutes, legacy);
    }
    await p.remove(_kLegacyBikeLimit);
  }

  static int _bikeLimit(int? v) => Settings.bikeLimitChoices.contains(v)
      ? v!
      : Settings.defaultBikeLimitMinutes;

  static double _clampOpacity(double? v) =>
      (v ?? Settings.defaultOverlayOpacity).clamp(
        Settings.minOverlayOpacity,
        Settings.maxOverlayOpacity,
      );

  /// 미니 지도 불투명도만 저장한다(안내 중 미니 지도 손잡이 슬라이더에서 바꾼 값). 범위 밖은 자른다.
  static Future<void> saveOverlayOpacity(double value) async {
    try {
      await (await SharedPreferences.getInstance()).setDouble(
        _kOverlayOpacity,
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
        (await SharedPreferences.getInstance()).getDouble(_kOverlayOpacity),
      );
    } catch (_) {
      return Settings.defaultOverlayOpacity;
    }
  }

  /// 음성 안내 설정만 읽는다. 안내 화면이 토큰·주소 없이 이 값만 필요할 때 쓴다. 못 읽으면 켜진 것으로 본다.
  static Future<bool> loadVoiceGuide() async {
    try {
      return (await SharedPreferences.getInstance()).getBool(_kVoiceGuide) ??
          true;
    } catch (_) {
      return true;
    }
  }

  static Future<bool> loadOverlayGuide() async {
    try {
      return (await SharedPreferences.getInstance()).getBool(_kOverlayGuide) ??
          false;
    } catch (_) {
      return false;
    }
  }

  Future<void> save(Settings s) async {
    final p = await SharedPreferences.getInstance();
    await p.setString(_kBaseUrl, normalizeBaseUrl(s.baseUrl));
    await p.setBool(_kVoiceGuide, s.voiceGuide);
    await p.setBool(_kOverlayGuide, s.overlayGuide);
    await p.setDouble(_kOverlayOpacity, _clampOpacity(s.overlayOpacity));
    await p.setInt(_kBikeLimitMinutes, _bikeLimit(s.bikeLimitMinutes));
    final token = s.token.trim();
    if (token.isEmpty) {
      await tokenStorage.delete();
    } else {
      await tokenStorage.write(token);
    }
    await p.remove(_kLegacyToken);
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
