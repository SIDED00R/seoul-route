import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import '../map/map_layers.dart';
import '../map/map_markers.dart';
import '../map/map_overlays.dart';
import '../route/itinerary.dart';
import '../route/leg_polyline.dart';
import '../route/plan_request.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import 'active_guide.dart';
import 'guide_banner.dart';
import 'guide_panel.dart';
import 'guide_session.dart';
import 'speed_profile.dart';
import 'voice_guide.dart';

/// 안내 화면. 진행 중인 안내(GuideSession)를 지도 위의 띠와 시트로 보여 준다. 안내 자체는 이 화면이 아니라 세션이
/// 들고 있어서 뒤로가기로 이 화면을 닫아도 위치 기록·음성·알림창은 이어진다 — "안내 종료" 를 눌러야 끝난다.
class GuideScreen extends StatefulWidget {
  const GuideScreen({
    super.key,
    required this.api,
    required this.request,
    required this.itinerary,
    this.speak,
    this.clock,
  });

  /// 이미 진행 중인 안내를 다시 연다(홈의 현재 안내에서).
  GuideScreen.resume(GuideSession session, {super.key})
    : api = session.api,
      request = session.request,
      itinerary = session.itinerary,
      speak = session.speak,
      clock = null;

  final ApiClient api;
  final PlanRequest request;
  final Itinerary itinerary;

  /// 음성 안내 발화. 기본은 폰 내장 음성(TtsSpeaker)이고 테스트에서 바꿔 끼운다.
  final Speak? speak;

  /// 현재 시각. 시간표로 구간을 넘기는 판정에 쓰며 테스트에서 바꿔 끼운다.
  final DateTime Function()? clock;

  @override
  State<GuideScreen> createState() => _GuideScreenState();
}

class _GuideScreenState extends State<GuideScreen> {
  /// 따라가기 모드에서 지도를 이 배율 밑으로는 줄이지 않는다(도보 안내에서 모퉁이가 보이는 정도).
  static const _followZoom = 17.0;

  final MapController _map = MapController();

  /// 띠와 시트 사이, 지도가 가려지지 않은 자리.
  final GlobalKey _visibleArea = GlobalKey();
  late final GuideSession _session;
  bool _follow = true; // 지도가 내 위치를 따라간다. 손으로 지도를 옮기면 꺼진다
  bool _mapReady = false;
  LatLng? _lastMoved;

  @override
  void initState() {
    super.initState();
    final running = ActiveGuide.instance.current;
    // 같은 여정으로 이미 안내 중이면 그 안내를 이어서 보여 준다(다시 시작하지 않는다).
    if (running != null &&
        !running.ended &&
        identical(running.itinerary, widget.itinerary)) {
      _session = running;
    } else {
      _session = GuideSession(
        api: widget.api,
        request: widget.request,
        itinerary: widget.itinerary,
        speak: widget.speak,
        clock: widget.clock,
      );
      ActiveGuide.instance.set(_session);
      _session.start();
    }
    _session.addListener(_onSession);
  }

  void _onSession() {
    if (!mounted) return;
    setState(() {});
    final here = _session.here;
    if (_follow && _mapReady && here != null && here != _lastMoved) {
      _lastMoved = here;
      _moveTo(
        here,
        _map.camera.zoom < _followZoom ? _followZoom : _map.camera.zoom,
      );
    }
  }

  /// point 가 지도의 가려지지 않은 자리 가운데에 오게 옮긴다.
  void _moveTo(LatLng point, double zoom) {
    final area = _visibleArea.currentContext?.findRenderObject();
    final screen = context.findRenderObject();
    final offset = area is RenderBox && screen is RenderBox
        ? area.localToGlobal(area.size.center(Offset.zero), ancestor: screen) -
              screen.size.center(Offset.zero)
        : Offset.zero;
    _map.move(point, zoom, offset: offset);
  }

  void _recenter(LatLng here) {
    setState(() => _follow = true);
    if (_mapReady) _moveTo(here, _followZoom);
  }

  Future<void> _end() async {
    final result = await _session.end();
    if (result == null) {
      return; // 못 보낸 샘플이 남았거나 trip 을 닫지 못했다. 사유는 세션 상태줄에 있고 다시 누르면 재시도한다
    }
    // 응답을 기다리는 동안 화면을 떠났어도 성공한 종료는 치운다. 그 사이 다른 안내를 시작했으면 그 세션을
    // 지우면 안 되므로 같은 것일 때만 치운다.
    if (identical(ActiveGuide.instance.current, _session)) {
      ActiveGuide.instance.clear();
    }
    if (!mounted) return;
    if (result.isNotEmpty) {
      await showDialog<void>(
        context: context,
        builder: (_) => AlertDialog(
          title: const Text('안내 종료'),
          content: Text(_summarizeResult(result)),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('확인'),
            ),
          ],
        ),
      );
    }
    if (mounted) Navigator.pop(context);
  }

  /// 종료 응답 요약: 이번 안내의 수단별 속도(채택 여부)와 갱신된 내 속도.
  String _summarizeResult(Map<String, dynamic> result) {
    final trip = (result['trip'] as Map<String, dynamic>?) ?? const {};
    final profile = (result['profile'] as Map<String, dynamic>?) ?? const {};
    String formatLine(String mode, String name) {
      final tripJson = (trip[mode] as Map<String, dynamic>?) ?? const {};
      final speed = tripJson['speed_mps'];
      final usedText = tripJson['used'] == true ? '반영' : '표본 부족·미반영';
      final tripText = speed == null
          ? '표본 없음'
          : '${(speed as num).toStringAsFixed(2)} m/s (${tripJson['pairs']}쌍, $usedText)';
      final mismatch = (tripJson['mismatch'] as num?)?.toInt() ?? 0;
      final mismatchText = mismatch > 0 ? ' · 활동 불일치 제외 $mismatch쌍' : '';
      final profileJson = profile[mode];
      final profileText = profileJson == null
          ? ''
          : ' · 내 속도 ${SpeedProfile.fromJson(profileJson as Map<String, dynamic>).label}';
      return '$name: $tripText$mismatchText$profileText';
    }

    return '샘플 ${result['samples']}개\n${formatLine('walk', '걷기')}\n${formatLine('bicycle', '자전거')}';
  }

  @override
  void dispose() {
    // 세션은 여기서 끝내지 않는다 — 화면을 닫아도 안내는 이어진다.
    _session.removeListener(_onSession);
    _map.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final session = _session;
    final tracker = session.tracker;
    return Scaffold(
      body: Stack(
        children: [
          _buildMap(tracker.current, session.here),
          Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              GuideBanner(
                leg: tracker.current,
                legNumber: tracker.index + 1,
                legCount: tracker.legs.length,
                instruction: session.instruction,
              ),
              Expanded(key: _visibleArea, child: _buildVisibleArea()),
              ConstrainedBox(
                // 글자를 크게 쓰는 폰에서도 지도와 띠의 자리를 남긴다.
                constraints: BoxConstraints(
                  maxHeight: MediaQuery.sizeOf(context).height * 0.5,
                ),
                child: GuidePanel(session: session, onEnd: _end),
              ),
            ],
          ),
        ],
      ),
    );
  }

  /// 지도 위 빈 자리에 얹는 것: 자료 출처와, 지도를 손으로 옮긴 뒤 내 위치로 돌아가는 버튼.
  Widget _buildVisibleArea() {
    final here = _session.here;
    return Stack(
      children: [
        const MapAttribution(),
        if (!_follow && here != null)
          Positioned(
            right: 14,
            bottom: 14,
            child: MapRoundButton(
              icon: AppIcons.currentLocation,
              tooltip: '내 위치로',
              onPressed: () => _recenter(here),
            ),
          ),
      ],
    );
  }

  /// 위 띠와 아래 시트가 가리는 자리. 화면이 낮으면(가로, 분할 화면) 경로를 맞출 자리가 남도록 줄인다.
  EdgeInsets get _routePadding {
    final height = MediaQuery.sizeOf(context).height;
    final scale = ((height - 120) / 520).clamp(0.0, 1.0);
    return EdgeInsets.fromLTRB(40, 190 * scale, 40, 330 * scale);
  }

  Widget _buildMap(Leg leg, LatLng? here) => FlutterMap(
    mapController: _map,
    options: MapOptions(
      initialCameraFit: CameraFit.bounds(
        bounds: LatLngBounds.fromPoints(
          _session.tracker.points.expand((points) => points).toList(),
        ),
        padding: _routePadding,
      ),
      backgroundColor: AppColors.mapPlaceholder,
      onMapReady: () => _mapReady = true,
      // 손으로 지도를 옮기면 따라가기를 멈춘다. 다시 켜는 버튼은 지도 오른쪽 아래에 나온다.
      onPositionChanged: (_, hasGesture) {
        if (hasGesture && _follow) setState(() => _follow = false);
      },
    ),
    children: [
      BaseTileLayer(
        urlTemplate: widget.api.tileUrlTemplate,
        headers: widget.api.tileHeaders,
      ),
      PolylineLayer(polylines: _buildPolylines()),
      MarkerLayer(
        markers: [
          buildIconMarker(
            LatLng(leg.toLatitude, leg.toLongitude),
            AppIcons.flag,
            AppColors.via,
            size: 28,
          ),
          if (here != null) buildMyLocationMarker(here),
        ],
      ),
    ],
  );

  /// 구간마다 한 줄. 지금 구간만 진하고, 그 줄이 다른 구간에 가리지 않게 맨 위에 그린다.
  List<Polyline> _buildPolylines() {
    final tracker = _session.tracker;
    final legs = tracker.legs; // 경로 이탈 재탐색으로 갈아 낀 구간을 그린다
    return [
      for (var i = 0; i < legs.length; i++)
        if (i != tracker.index)
          buildLegPolyline(legs[i], tracker.points[i], faded: true),
      buildLegPolyline(tracker.current, tracker.points[tracker.index]),
    ];
  }
}
