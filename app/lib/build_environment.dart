import 'package:flutter/services.dart' show appFlavor;

/// 빌드 시 고정되는 환경. Android product flavor(`--flavor dev|prod`)와 `--dart-define-from-file` 의 값으로 정해진다.
/// dev 는 설정 화면에서 서버 주소와 개발용 토큰을 넣고, prod 는 빌드에 박힌 주소와 Google 로그인만 쓴다.
/// 운영 앱을 개발 서버에 붙이는 실수를 앱 쪽에서 막는다(서버 쪽은 AUTH_ALLOWED_EMAILS).
abstract final class BuildEnvironment {
  /// flavor 이름. 테스트·flavor 없이 실행하면 null 이라 dev 로 본다.
  static const String _flavor = appFlavor ?? 'dev';

  static const bool isProduction = _flavor == 'prod';

  /// prod 빌드에 박힌 서버 주소. prod 인데 비어 있으면 잘못 빌드된 것이라 설정 화면이 알려 준다.
  static const String fixedBaseUrl = String.fromEnvironment('API_BASE_URL');

  /// 카카오 지도 SDK 키. 비어 있으면 모든 지도를 VWorld 타일로 그린다. 패키지명과 서명 해시를 카카오 콘솔에 등록해야
  /// 통하는 키라 앱에 넣는다.
  static const String kakaoNativeAppKey = String.fromEnvironment(
    'KAKAO_NATIVE_APP_KEY',
  );
}
