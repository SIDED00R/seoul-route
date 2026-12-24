import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../theme/app_colors.dart';

// child 의 key 는 모양의 이름이다. 카카오 지도(KakaoMapOverlays)가 key 가 같으면 같은 그림으로 보고 다시 만들지 않는다.

const _shadow = [
  BoxShadow(color: AppColors.shadow, blurRadius: 4, offset: Offset(0, 1)),
];

/// 출발·경유·도착처럼 경로가 지나는 지점. 색 고리 안이 희다.
Marker buildStopMarker(LatLng point, Color color, {double size = 20}) => Marker(
  point: point,
  width: size,
  height: size,
  child: DecoratedBox(
    key: ValueKey((color, size)),
    decoration: BoxDecoration(
      shape: BoxShape.circle,
      color: AppColors.surface,
      border: Border.all(color: color, width: size * 0.32),
      boxShadow: _shadow,
    ),
  ),
);

/// 아이콘으로 뜻을 알리는 지점(횡단보도, 따릉이 대여소).
Marker buildIconMarker(
  LatLng point,
  IconData icon,
  Color color, {
  double size = 24,
}) => Marker(
  point: point,
  width: size,
  height: size,
  child: DecoratedBox(
    key: ValueKey((icon, color, size)),
    decoration: BoxDecoration(
      shape: BoxShape.circle,
      color: color,
      border: Border.all(color: AppColors.surface, width: 1.5),
      boxShadow: _shadow,
    ),
    child: Icon(icon, color: AppColors.onPrimary, size: size * 0.62),
  ),
);

/// 내 위치. 옅은 원 안의 파란 점이다.
Marker buildMyLocationMarker(LatLng point) => Marker(
  point: point,
  width: 38,
  height: 38,
  child: DecoratedBox(
    key: const ValueKey('내 위치'),
    decoration: BoxDecoration(
      shape: BoxShape.circle,
      color: AppColors.primary.withValues(alpha: 0.2),
    ),
    child: Center(
      child: Container(
        width: 19,
        height: 19,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: AppColors.primary,
          border: Border.all(color: AppColors.surface, width: 3),
          boxShadow: _shadow,
        ),
      ),
    ),
  ),
);
