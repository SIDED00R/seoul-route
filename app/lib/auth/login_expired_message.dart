import '../build_environment.dart';

/// 서버가 401 을 줬을 때의 안내. prod 설정에는 토큰 입력 칸이 없어 Google 로그인을 다시 하게 한다.
const loginExpiredMessage = BuildEnvironment.isProduction
    ? '로그인이 만료됨 — 설정에서 Google 계정으로 다시 로그인하세요'
    : '토큰이 없거나 만료됨 — 설정에서 입력';
