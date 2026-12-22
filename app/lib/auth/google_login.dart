import 'package:google_sign_in/google_sign_in.dart';

import '../api_client.dart';

/// Google 계정으로 로그인해 서버 JWT 를 받는다.
/// 서버의 웹 클라이언트와 같은 Google Cloud 프로젝트에 이 앱의 패키지명·서명 SHA-1 로 만든 Android 클라이언트가 있어야
/// 한다(없으면 GoogleSignInException 으로 실패한다).
class GoogleLogin {
  const GoogleLogin(this.api);

  final ApiClient api; // token 은 비어 있어도 된다(무인증 경로만 쓴다)

  /// 계정 선택 창을 띄우고 서버 JWT 를 돌려준다. 사용자가 취소하면 null.
  Future<String?> signIn() async {
    final clientId = await api.fetchGoogleClientId();
    if (clientId.isEmpty) {
      throw StateError('서버에 Google 로그인이 설정돼 있지 않습니다(GOOGLE_OAUTH_CLIENT_ID)');
    }
    final google = GoogleSignIn.instance;
    await google.initialize(serverClientId: clientId);
    final GoogleSignInAccount account;
    try {
      account = await google.authenticate();
    } on GoogleSignInException catch (e) {
      if (e.code == GoogleSignInExceptionCode.canceled) return null;
      rethrow;
    }
    final idToken = account.authentication.idToken;
    if (idToken == null) {
      throw StateError('Google 이 ID 토큰을 주지 않았습니다');
    }
    return api.loginGoogle(idToken);
  }
}
