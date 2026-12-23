import 'package:flutter/painting.dart';

/// 앱 화면의 색. 화면은 색을 직접 적지 않고 여기서 고른다. 노선 색만 서버가 준 값을 쓴다(route/mode_icon.dart).
abstract final class AppColors {
  static const primary = Color(0xFF1B64DA);
  static const onPrimary = Color(0xFFFFFFFF);
  static const surface = Color(0xFFFFFFFF);

  static const text = Color(0xFF1D2733);
  static const secondaryText = Color(0xFF64717F);
  static const faintIcon = Color(0xFF8794A1);

  static const divider = Color(0xFFE9EDF0);
  static const outline = Color(0xFFD5DCE4);
  static const grip = Color(0xFFCFD6DD);
  static const shadow = Color(0x33192D4B);

  /// 고른 줄의 바탕.
  static const selected = Color(0xFFEEF4FD);

  /// 실시간 표시와 오류.
  static const alert = Color(0xFFD1362F);

  static const origin = primary;
  static const via = Color(0xFFE58A00);
  static const destination = Color(0xFFE03E36);
  static const bike = Color(0xFF5A9E2F);

  static const walkFill = Color(0xFFE3E7EC);
  static const walkText = Color(0xFF56626F);

  static const softButton = Color(0xFFEAF0F8);
  static const softButtonText = Color(0xFF1D3F73);
  static const endButton = Color(0xFFFDECEA);
  static const endButtonText = Color(0xFFC5281F);

  /// 지도 위 상태 표시줄 뒤에 까는 반투명 띠.
  static const statusBarHaze = Color(0xC7FFFFFF);

  /// 지도가 뜨기 전 바탕.
  static const mapPlaceholder = Color(0xFFEDF0F2);
}
