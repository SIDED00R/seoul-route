import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../theme/app_colors.dart';
import 'itinerary.dart';
import 'mode_icon.dart';
import 'polyline.dart';

/// 구간의 경로선. 서버가 선을 주지 않은 구간은 양 끝을 잇는다.
List<LatLng> resolveLegPoints(Leg leg) => leg.polyline.isEmpty
    ? [
        LatLng(leg.fromLatitude, leg.fromLongitude),
        LatLng(leg.toLatitude, leg.toLongitude),
      ]
    : decodePolyline(leg.polyline);

/// 지도에 그릴 구간 한 줄. 흰 테두리를 둘러 바탕 지도의 길과 구분한다. 도보는 점선이다.
/// faded 는 안내 중 지금 구간이 아닌 줄이다.
Polyline buildLegPolyline(Leg leg, List<LatLng> points, {bool faded = false}) {
  final color = resolveMapLineColor(leg);
  final isWalk = leg.mode == 'WALK';
  return Polyline(
    points: points,
    color: faded ? color.withValues(alpha: 0.4) : color,
    strokeWidth: isWalk ? 5.5 : 6.5,
    borderStrokeWidth: faded ? 0 : 3.5,
    borderColor: AppColors.surface,
    pattern: isWalk
        ? const StrokePattern.dotted()
        : const StrokePattern.solid(),
  );
}
