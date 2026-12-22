import 'package:flutter/material.dart';

import 'itinerary.dart';

/// leg 의 수단 아이콘.
IconData resolveModeIcon(Leg leg) {
  switch (leg.mode) {
    case 'WALK':
      return Icons.directions_walk;
    case 'BICYCLE':
      return Icons.pedal_bike;
    case 'BUS':
      return Icons.directions_bus;
    case 'SUBWAY':
    case 'RAIL':
      return Icons.subway;
    default:
      return Icons.commute;
  }
}

/// leg 색. 서버가 노선 색(GTFS route_color)을 줬으면 그 색, 아니면 수단별 기본 팔레트. 목록과 지도 폴리라인이 같은 색을 쓴다.
Color resolveModeColor(Leg leg) =>
    _parseHexadecimalColor(leg.color) ?? _resolveDefaultModeColor(leg);

/// 노선 색 위에 얹을 글자색. 서버가 준 값이 없으면 흰색.
Color resolveLegTextColor(Leg leg) =>
    _parseHexadecimalColor(leg.textColor) ?? Colors.white;

/// "00A84D" 같은 6자리 16진수를 색으로. 형식이 아니면 null.
Color? _parseHexadecimalColor(String hexadecimal) {
  if (hexadecimal.length != 6) return null;
  final value = int.tryParse(hexadecimal, radix: 16);
  return value == null ? null : Color(0xFF000000 | value);
}

Color _resolveDefaultModeColor(Leg leg) {
  switch (leg.mode) {
    case 'WALK':
      return Colors.grey.shade700;
    case 'BICYCLE':
      return Colors.green.shade700;
    case 'BUS':
      return Colors.blue.shade700;
    case 'SUBWAY':
    case 'RAIL':
      return Colors.deepOrange.shade700;
    default:
      return Colors.purple.shade700;
  }
}
