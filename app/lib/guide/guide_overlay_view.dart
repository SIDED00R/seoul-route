import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../map/map_layers.dart';
import '../map/map_markers.dart';
import '../theme/app_colors.dart';
import '../theme/app_theme.dart';
import 'guide_overlay.dart';

/// 안내 미니 지도 창의 화면. 앱과 다른 Flutter 엔진에서 돌며 네이티브가 넘겨준 GuideOverlaySnapshot 을 그린다.
void runGuideOverlay() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const _GuideOverlayApplication());
}

class _GuideOverlayApplication extends StatelessWidget {
  const _GuideOverlayApplication();

  @override
  Widget build(BuildContext context) => MaterialApp(
    debugShowCheckedModeBanner: false,
    theme: buildAppTheme(),
    builder: (context, child) {
      final media = MediaQuery.of(context);
      return MediaQuery(
        data: media.copyWith(textScaler: const TextScaler.linear(1)),
        child: child!,
      );
    },
    home: const Material(
      type: MaterialType.transparency,
      child: _GuideOverlayView(),
    ),
  );
}

class _GuideOverlayView extends StatefulWidget {
  const _GuideOverlayView();

  @override
  State<_GuideOverlayView> createState() => _GuideOverlayViewState();
}

class _GuideOverlayViewState extends State<_GuideOverlayView> {
  static const _channel = MethodChannel('seoul_route/guide_overlay_data');
  final MapController _map = MapController();
  GuideOverlaySnapshot? _snapshot;
  bool _mapReady = false;

  @override
  void initState() {
    super.initState();
    _channel.setMethodCallHandler((call) async {
      if (call.method != 'update' || call.arguments is! Map) return;
      final snapshot = GuideOverlaySnapshot.fromMap(
        call.arguments as Map<dynamic, dynamic>,
      );
      if (!mounted) return;
      setState(() => _snapshot = snapshot);
      final center =
          snapshot.here ??
          snapshot.turn ??
          (snapshot.points.isEmpty ? null : snapshot.points.first);
      if (_mapReady && center != null) _map.move(center, 17);
    });
    unawaited(_channel.invokeMethod<void>('ready'));
  }

  @override
  void dispose() {
    _channel.setMethodCallHandler(null);
    _map.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final snapshot = _snapshot;
    if (snapshot == null) {
      return const ColoredBox(
        color: Color(0xCCFFFFFF),
        child: Center(
          child: Text('안내 준비 중…', textScaler: TextScaler.noScaling),
        ),
      );
    }
    final center =
        snapshot.here ??
        snapshot.turn ??
        (snapshot.points.isEmpty
            ? const LatLng(37.5665, 126.978)
            : snapshot.points.first);
    return ColoredBox(
      color: const Color(0xE6FFFFFF),
      // 창 높이가 고정이라 문구가 필요한 높이를 먼저 쓰고 지도가 나머지를 채운다. 글꼴마다 줄 높이가 달라 문구 높이를
      // 고정하면 잘린다.
      child: Column(
        children: [
          Expanded(child: _buildMap(snapshot, center)),
          ConstrainedBox(
            constraints: const BoxConstraints(minHeight: 90),
            child: _buildInstruction(snapshot),
          ),
        ],
      ),
    );
  }

  Widget _buildMap(GuideOverlaySnapshot snapshot, LatLng center) {
    return FlutterMap(
      mapController: _map,
      options: MapOptions(
        initialCenter: center,
        initialZoom: 17,
        interactionOptions: const InteractionOptions(
          flags: InteractiveFlag.none,
        ),
        onMapReady: () => _mapReady = true,
      ),
      children: [
        if (snapshot.baseUrl.isNotEmpty)
          BaseTileLayer(
            urlTemplate: '${snapshot.baseUrl}/tiles/{z}/{x}/{y}.png',
            headers: {'Authorization': 'Bearer ${snapshot.token}'},
          ),
        if (snapshot.points.length > 1)
          PolylineLayer(
            polylines: [
              Polyline(
                points: snapshot.points,
                color: Color(snapshot.color),
                strokeWidth: 7,
                borderStrokeWidth: 3,
                borderColor: AppColors.surface,
              ),
            ],
          ),
        MarkerLayer(markers: _buildMarkers(snapshot)),
        const MapAttribution(),
      ],
    );
  }

  /// 다음 회전점과 내 위치. 아는 것만 찍는다.
  List<Marker> _buildMarkers(GuideOverlaySnapshot snapshot) {
    return [
      if (snapshot.turn != null)
        buildIconMarker(
          snapshot.turn!,
          _selectTurnIcon(snapshot.turnDirection),
          AppColors.via,
          size: 30,
        ),
      if (snapshot.here != null) buildMyLocationMarker(snapshot.here!),
    ];
  }

  /// 회전 방향(OTP relativeDirection)이나 횡단보도의 아이콘. 빈 문자열(구간 끝)과 아래에 없는 값은 깃발이다.
  IconData _selectTurnIcon(String direction) => switch (direction) {
    'CROSSWALK' => Icons.directions_walk,
    'SLIGHTLY_LEFT' => Icons.turn_slight_left,
    'SLIGHTLY_RIGHT' => Icons.turn_slight_right,
    // turn_sharp_* 는 화살촉이 앞을 향해 뒤로 꺾는 회전으로 보이지 않는다.
    'LEFT' || 'HARD_LEFT' => Icons.turn_left,
    'RIGHT' || 'HARD_RIGHT' => Icons.turn_right,
    'UTURN_LEFT' => Icons.u_turn_left,
    'UTURN_RIGHT' => Icons.u_turn_right,
    // 이름의 left·right 는 나가는 쪽이다. roundabout_left 가 반시계로 도는 그림이다.
    'CIRCLE_CLOCKWISE' => Icons.roundabout_right,
    'CIRCLE_COUNTERCLOCKWISE' => Icons.roundabout_left,
    'ELEVATOR' => Icons.elevator,
    'ENTER_STATION' || 'EXIT_STATION' => Icons.subway,
    _ => Icons.flag,
  };

  /// 지금·다음 안내 문구와 남은 시간·도착 시각.
  Widget _buildInstruction(GuideOverlaySnapshot snapshot) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
      child: Row(
        children: [
          Expanded(child: _buildCues(snapshot)),
          const SizedBox(width: 8),
          Text(
            '${snapshot.remainMinutes}분\n${snapshot.arrival}',
            textAlign: TextAlign.right,
            textScaler: TextScaler.noScaling,
            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
          ),
        ],
      ),
    );
  }

  Widget _buildCues(GuideOverlaySnapshot snapshot) {
    return Column(
      mainAxisAlignment: MainAxisAlignment.center,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          snapshot.now,
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
          textScaler: TextScaler.noScaling,
          style: const TextStyle(fontSize: 15, fontWeight: FontWeight.bold),
        ),
        Text(
          '다음: ${snapshot.next}',
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
          textScaler: TextScaler.noScaling,
          style: const TextStyle(fontSize: 12),
        ),
      ],
    );
  }
}
