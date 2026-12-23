import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';

import '../api_client.dart';
import '../theme/app_colors.dart';
import 'app_map_controller.dart';
import 'map_layers.dart';

/// VWorld 타일로 그리는 지도. 카카오 지도를 쓸 수 없을 때 AppMap 이 고른다.
class TileMapView extends StatefulWidget {
  const TileMapView({
    super.key,
    required this.api,
    required this.controller,
    required this.initialFit,
    required this.lines,
    required this.marks,
    required this.closeUpMarks,
    required this.onMovedByHand,
  });

  final ApiClient? api;
  final AppMapController controller;
  final CameraFit initialFit;
  final List<Polyline> lines;
  final List<Marker> marks;
  final List<Marker> closeUpMarks;
  final VoidCallback? onMovedByHand;

  @override
  State<TileMapView> createState() => _TileMapViewState();
}

class _TileMapViewState extends State<TileMapView> implements MapEngine {
  final MapController _map = MapController();

  @override
  void dispose() {
    widget.controller.detach(this);
    _map.dispose();
    super.dispose();
  }

  @override
  void moveCamera(CameraMove move) {
    final camera = move(_map.camera);
    _map.move(camera.center, camera.zoom);
  }

  /// VWorld 지도에는 로고가 없다.
  @override
  void placeLogo(LogoPlace place) {}

  @override
  Widget build(BuildContext context) {
    final api = widget.api;
    return FlutterMap(
      mapController: _map,
      options: MapOptions(
        initialCameraFit: widget.initialFit,
        backgroundColor: AppColors.mapPlaceholder,
        // flutter_map 은 이 콜백을 부른 바로 뒤에 처음 비출 자리를 맞춘다. 그 전에 옮긴 것은 덮어써진다.
        onMapReady: () => scheduleMicrotask(() {
          if (mounted) widget.controller.attach(this);
        }),
        onPositionChanged: (_, hasGesture) {
          if (hasGesture) widget.onMovedByHand?.call();
        },
      ),
      children: [
        if (api != null)
          BaseTileLayer(
            urlTemplate: api.tileUrlTemplate,
            headers: api.tileHeaders,
          ),
        PolylineLayer(polylines: widget.lines),
        _CloseUpLayer(marks: widget.closeUpMarks),
        MarkerLayer(markers: widget.marks),
      ],
    );
  }
}

/// 가까이 볼 때만 보이는 표시.
class _CloseUpLayer extends StatelessWidget {
  const _CloseUpLayer({required this.marks});

  static const _minimumZoom = 15.0;

  final List<Marker> marks;

  @override
  Widget build(BuildContext context) =>
      MapCamera.of(context).zoom < _minimumZoom
      ? const SizedBox()
      : MarkerLayer(markers: marks);
}
