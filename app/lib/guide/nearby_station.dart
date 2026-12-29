import 'package:latlong2/latlong.dart';

/// 가까운 지하철역과 승강장이 지상에서 얼마나 깊은지(서버 GET /subway/nearest-station).
class NearbyStation {
  const NearbyStation({
    required this.name,
    required this.position,
    required this.platformDepthsMeters,
    required this.allDepthsKnown,
  });

  factory NearbyStation.fromJson(Map<String, dynamic> json) => NearbyStation(
    name: json['name'] as String,
    position: LatLng(
      (json['latitude'] as num).toDouble(),
      (json['longitude'] as num).toDouble(),
    ),
    platformDepthsMeters: [
      for (final meters in json['platform_depths_meters'] as List<dynamic>)
        (meters as num).toDouble(),
    ],
    allDepthsKnown: json['all_depths_known'] as bool,
  );

  final String name;
  final LatLng position;

  /// 노선마다의 승강장 깊이(m). 지상보다 높은 승강장은 음수다.
  final List<double> platformDepthsMeters;

  /// 거짓이면 platformDepthsMeters 에 없는 노선의 승강장이 더 있다.
  final bool allDepthsKnown;
}
