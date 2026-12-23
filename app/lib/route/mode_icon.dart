import 'package:flutter/widgets.dart';

import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import 'itinerary.dart';

/// leg 의 수단 아이콘.
IconData resolveModeIcon(Leg leg) {
  switch (leg.mode) {
    case 'WALK':
      return AppIcons.walk;
    case 'BICYCLE':
      return AppIcons.bike;
    case 'BUS':
      return AppIcons.bus;
    case 'SUBWAY':
    case 'RAIL':
      return AppIcons.train;
    default:
      return AppIcons.route;
  }
}

/// leg 색. 서버가 노선 색(GTFS route_color)을 줬으면 그 색, 아니면 수단별 기본 팔레트.
Color resolveModeColor(Leg leg) =>
    _parseHexadecimalColor(leg.color) ?? _resolveDefaultModeColor(leg);

/// 지도에 그리는 선의 색. 도보는 회색이면 길과 섞여 안 보이므로 앱의 파랑으로 그린다.
Color resolveMapLineColor(Leg leg) =>
    leg.mode == 'WALK' ? AppColors.primary : resolveModeColor(leg);

/// 노선 색 위에 얹을 글자색. 서버가 준 값이 없으면 흰색.
Color resolveLegTextColor(Leg leg) =>
    _parseHexadecimalColor(leg.textColor) ?? AppColors.onPrimary;

/// "00A84D" 같은 6자리 16진수를 색으로. 형식이 아니면 null.
Color? _parseHexadecimalColor(String hexadecimal) {
  if (hexadecimal.length != 6) return null;
  final value = int.tryParse(hexadecimal, radix: 16);
  return value == null ? null : Color(0xFF000000 | value);
}

Color _resolveDefaultModeColor(Leg leg) {
  switch (leg.mode) {
    case 'WALK':
      return AppColors.walkText;
    case 'BICYCLE':
      return AppColors.bike;
    case 'BUS':
      return const Color(0xFF0068B7);
    case 'SUBWAY':
    case 'RAIL':
      return const Color(0xFF3D4DA5);
    default:
      return const Color(0xFF6A1B9A);
  }
}
