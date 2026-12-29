import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'app_colors.dart';

const _fontFamily = 'SUIT';
const _buttonRadius = 14.0;

/// 날짜 고르는 창 위의 "12월 23일 (수)".
const _pickerHeadline = TextStyle(
  fontFamily: _fontFamily,
  fontSize: 24,
  fontWeight: FontWeight.w700,
);

/// 앱과 안내 미니 지도(guide/guide_overlay_view.dart)가 같이 쓰는 테마.
ThemeData buildAppTheme() {
  final scheme = ColorScheme.fromSeed(seedColor: AppColors.primary).copyWith(
    primary: AppColors.primary,
    onPrimary: AppColors.onPrimary,
    primaryContainer: AppColors.softButton,
    onPrimaryContainer: AppColors.softButtonText,
    secondaryContainer: AppColors.softButton,
    onSecondaryContainer: AppColors.softButtonText,
    tertiaryContainer: AppColors.softButton,
    onTertiaryContainer: AppColors.softButtonText,
    surface: AppColors.surface,
    surfaceContainerHighest: AppColors.walkFill,
    onSurface: AppColors.text,
    onSurfaceVariant: AppColors.secondaryText,
    outline: AppColors.outline,
    outlineVariant: AppColors.divider,
    error: AppColors.alert,
  );
  final base = ThemeData(colorScheme: scheme, fontFamily: _fontFamily);
  return _applyPopupThemes(base).copyWith(
    scaffoldBackgroundColor: AppColors.surface,
    textTheme: _buildTextTheme(base.textTheme),
    appBarTheme: _buildAppBarTheme(),
    dividerTheme: const DividerThemeData(
      color: AppColors.divider,
      space: 1,
      thickness: 1,
    ),
    filledButtonTheme: FilledButtonThemeData(style: _buttonStyle),
    outlinedButtonTheme: OutlinedButtonThemeData(style: _buttonStyle),
    textButtonTheme: TextButtonThemeData(style: _buttonStyle),
  );
}

/// 화면 위에 뜨는 창, 시트, 메뉴의 바탕을 흰색으로 맞춘다.
ThemeData _applyPopupThemes(ThemeData base) => base.copyWith(
  dialogTheme: DialogThemeData(
    backgroundColor: AppColors.surface,
    titleTextStyle: AppTextStyles.sectionTitle.copyWith(
      fontFamily: _fontFamily,
      fontSize: 18,
      color: AppColors.text,
    ),
  ),
  bottomSheetTheme: const BottomSheetThemeData(
    backgroundColor: AppColors.surface,
    surfaceTintColor: Colors.transparent,
  ),
  popupMenuTheme: const PopupMenuThemeData(color: AppColors.surface),
  datePickerTheme: const DatePickerThemeData(
    backgroundColor: AppColors.surface,
    headerHeadlineStyle: _pickerHeadline,
  ),
  timePickerTheme: const TimePickerThemeData(
    backgroundColor: AppColors.surface,
  ),
);

final ButtonStyle _buttonStyle = ButtonStyle(
  shape: WidgetStatePropertyAll(
    RoundedRectangleBorder(borderRadius: BorderRadius.circular(_buttonRadius)),
  ),
  textStyle: const WidgetStatePropertyAll(
    TextStyle(
      fontFamily: _fontFamily,
      fontSize: 15,
      fontWeight: FontWeight.w700,
    ),
  ),
);

/// 화면 아래를 가로로 채우는 큰 버튼("안내 시작").
final ButtonStyle wideButtonStyle = FilledButton.styleFrom(
  minimumSize: const Size.fromHeight(52),
  textStyle: const TextStyle(
    fontFamily: _fontFamily,
    fontSize: 16.5,
    fontWeight: FontWeight.w700,
  ),
);

/// 화면이 따로 정하는 글자 모양. 나머지는 테마의 bodyMedium 을 그대로 쓴다.
abstract final class AppTextStyles {
  static const _numbers = [FontFeature.tabularFigures()];

  /// 상세와 안내의 가장 큰 시간("31분", "22:52").
  static const hugeTime = TextStyle(
    fontSize: 27,
    fontWeight: FontWeight.w800,
    letterSpacing: -0.6,
    fontFeatures: _numbers,
  );

  /// 경로 목록의 소요 시간.
  static const bigTime = TextStyle(
    fontSize: 23,
    fontWeight: FontWeight.w800,
    letterSpacing: -0.6,
    fontFeatures: _numbers,
  );

  /// 안내의 지금 할 일.
  static const headline = TextStyle(
    fontSize: 24,
    height: 1.25,
    fontWeight: FontWeight.w800,
    letterSpacing: -0.6,
  );

  static const sectionTitle = TextStyle(
    fontSize: 16.5,
    fontWeight: FontWeight.w700,
  );

  static const strong = TextStyle(
    fontSize: 15,
    fontWeight: FontWeight.w600,
    fontFeatures: _numbers,
  );

  static const small = TextStyle(
    fontSize: 13,
    color: AppColors.secondaryText,
    fontFeatures: _numbers,
  );

  /// 경로 목록의 "최소 시간, 최소 환승".
  static const smallPrimary = TextStyle(
    fontSize: 13,
    fontWeight: FontWeight.w700,
    color: AppColors.primary,
  );

  static const smallAlert = TextStyle(
    fontSize: 13,
    fontWeight: FontWeight.w700,
    color: AppColors.alert,
    fontFeatures: _numbers,
  );
}

AppBarTheme _buildAppBarTheme() => const AppBarTheme(
  backgroundColor: AppColors.surface,
  foregroundColor: AppColors.text,
  surfaceTintColor: Colors.transparent,
  scrolledUnderElevation: 0,
  systemOverlayStyle: SystemUiOverlayStyle.dark,
  titleTextStyle: TextStyle(
    fontFamily: _fontFamily,
    fontSize: 17,
    fontWeight: FontWeight.w700,
    color: AppColors.text,
  ),
);

TextTheme _buildTextTheme(TextTheme base) => base
    .apply(bodyColor: AppColors.text, displayColor: AppColors.text)
    .copyWith(
      bodyLarge: base.bodyLarge?.copyWith(
        color: AppColors.text,
        fontSize: 15,
        fontWeight: FontWeight.w600,
        letterSpacing: -0.15,
      ),
      bodyMedium: base.bodyMedium?.copyWith(
        color: AppColors.text,
        letterSpacing: -0.15,
      ),
      bodySmall: base.bodySmall?.copyWith(
        color: AppColors.secondaryText,
        fontSize: 13,
        letterSpacing: -0.1,
      ),
      titleMedium: base.titleMedium?.copyWith(
        color: AppColors.text,
        fontWeight: FontWeight.w700,
      ),
    );
