import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import '../itinerary/itinerary.dart';
import '../itinerary/leg_polyline.dart';
import '../map/app_map.dart';
import '../map/app_map_controller.dart';
import '../map/map_layers.dart';
import '../map/map_markers.dart';
import '../place/place.dart';
import '../plan/plan_request.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';

/// 경로 하나를 그린 지도. 경로 목록의 미리 보기와 경로 상세가 같이 쓴다. 다른 경로가 오면 그 경로에 맞춰 다시 비춘다.
/// 경로를 찾는 동안에는 itinerary 가 null 이고 출발·경유·도착만 찍는다.
class RouteMap extends StatefulWidget {
  const RouteMap({
    super.key,
    required this.api,
    required this.request,
    required this.itinerary,
    this.padding = const EdgeInsets.all(32),
    this.attributionBottom = 0,
  });

  final ApiClient api;
  final PlanRequest request;
  final Itinerary? itinerary;

  /// 경로를 비출 때 비워 둘 가장자리. 지도를 가리는 시트와 버튼의 자리다.
  final EdgeInsets padding;
  final double attributionBottom;

  @override
  State<RouteMap> createState() => _RouteMapState();
}

class _RouteMapState extends State<RouteMap> {
  final AppMapController _map = AppMapController();
  late List<List<LatLng>> _legPoints = _resolveAllLegPoints();

  List<List<LatLng>> _resolveAllLegPoints() => [
    for (final leg in widget.itinerary?.legs ?? const <Leg>[])
      resolveLegPoints(leg),
  ];

  @override
  void didUpdateWidget(RouteMap old) {
    super.didUpdateWidget(old);
    if (identical(old.itinerary, widget.itinerary) &&
        identical(old.request, widget.request)) {
      return;
    }
    _legPoints = _resolveAllLegPoints();
    _map.fit(_fitRoute());
  }

  @override
  void dispose() {
    _map.dispose();
    super.dispose();
  }

  CameraFit _fitRoute() {
    final request = widget.request;
    return CameraFit.bounds(
      bounds: LatLngBounds.fromPoints([
        for (final place in [
          request.origin,
          ...request.via,
          request.destination,
        ])
          _toPoint(place),
        ..._legPoints.expand((points) => points),
      ]),
      padding: widget.padding,
      maxZoom: 17,
    );
  }

  static LatLng _toPoint(Place place) =>
      LatLng(place.latitude, place.longitude);

  @override
  Widget build(BuildContext context) {
    final legs = widget.itinerary?.legs ?? const <Leg>[];
    return Stack(
      children: [
        AppMap(
          api: widget.api,
          controller: _map,
          initialFit: _fitRoute(),
          lines: [
            for (var i = 0; i < legs.length; i++)
              buildLegPolyline(legs[i], _legPoints[i]),
          ],
          closeUpMarks: _buildCrosswalkMarkers(legs),
          marks: [
            for (final leg in legs)
              if (leg.rentedBike) ..._buildRentalMarkers(leg),
            ..._buildStopMarkers(),
          ],
        ),
        MapAttribution(map: _map, bottom: widget.attributionBottom),
      ],
    );
  }

  /// 건너는 횡단보도. 멀리서 보면 서로 겹쳐 경로를 가리므로 가까이 볼 때만 찍는다.
  List<Marker> _buildCrosswalkMarkers(List<Leg> legs) => [
    for (final leg in legs)
      for (final step in leg.steps)
        if (step.crosswalk)
          buildIconMarker(
            LatLng(step.latitude, step.longitude),
            AppIcons.walk,
            AppColors.via,
            size: 17,
          ),
  ];

  /// 따릉이를 빌리고 반납하는 대여소.
  List<Marker> _buildRentalMarkers(Leg leg) => [
    buildIconMarker(
      LatLng(leg.fromLatitude, leg.fromLongitude),
      AppIcons.bike,
      AppColors.bike,
    ),
    buildIconMarker(
      LatLng(leg.toLatitude, leg.toLongitude),
      AppIcons.parking,
      AppColors.bike,
    ),
  ];

  List<Marker> _buildStopMarkers() {
    final request = widget.request;
    return [
      buildStopMarker(_toPoint(request.origin), AppColors.origin),
      for (final via in request.via)
        buildStopMarker(_toPoint(via), AppColors.via),
      buildStopMarker(_toPoint(request.destination), AppColors.destination),
    ];
  }
}
