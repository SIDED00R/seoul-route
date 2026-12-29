import 'package:latlong2/latlong.dart';

/// 가까운 지하철역과 승강장이 지상에서 얼마나 깊은지(서버 GET /subway/nearest-station).
class NearbyStation {
  const NearbyStation({
    required this.name,
    required this.position,
    required this.platformDepthsMeters,
    required this.unknownUnderground,
    required this.unknownSurface,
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
    unknownUnderground: json['unknown_underground'] as bool,
    unknownSurface: json['unknown_surface'] as bool,
  );

  final String name;
  final LatLng position;

  /// 승강장들의 깊이(m). 지상보다 높은 승강장은 음수다. 노선마다 지면 높이가 크게 다른 역은 승강장 하나에 값이 여럿이다.
  final List<double> platformDepthsMeters;

  /// platformDepthsMeters 에 없는 지하 승강장이 더 있는지.
  final bool unknownUnderground;

  /// platformDepthsMeters 에 없는 지상이나 고가 승강장이 더 있는지.
  final bool unknownSurface;
}
