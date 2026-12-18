import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../api/client.dart';
import '../format/leg_endpoint_name.dart';
import '../guide/active_guide.dart';
import '../guide/activity_classifier.dart';
import '../guide/geo.dart';
import '../guide/guide_session.dart';
import '../guide/voice_guide.dart';
import '../models/itinerary.dart';
import '../models/plan_request.dart';
import '../models/trace_sample.dart';
import '../widgets/guide_card.dart';
import '../widgets/mode_icon.dart';

/// 안내 화면. 진행 중인 안내(GuideSession)를 지도·카드·버튼으로 보여 준다. 안내 자체는 이 화면이 아니라 세션이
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

  /// 이미 진행 중인 안내를 다시 연다("현재 경로" 탭·홈에서).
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
  static const followZoom = 17.0;

  final MapController _map = MapController();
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
      _map.move(
        here,
        _map.camera.zoom < followZoom ? followZoom : _map.camera.zoom,
      );
    }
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
    final here = session.here;
    final leg = tracker.current;
    return Scaffold(
      appBar: AppBar(
        title: Text('안내 · 구간 ${tracker.index + 1}/${tracker.legs.length}'),
      ),
      body: Column(
        children: [
          GuideCard(
            icon: resolveModeIcon(leg),
            color: resolveModeColor(leg),
            arrival: session.arrival,
            remainMinutes: session.remainMinutes,
            now: session.instr.now,
            next: session.instr.next,
          ),
          ..._buildActions(),
          Expanded(
            child: Stack(
              children: [
                _buildMap(leg, here),
                if (!_follow && here != null) _buildRecenterButton(here),
              ],
            ),
          ),
          _buildFooter(context, leg, here),
        ],
      ),
    );
  }

  Widget _buildFooter(BuildContext context, Leg leg, LatLng? here) {
    // 끝까지 남은 거리는 걷거나 타고 가는 구간에서만 쓸모가 있다.
    final remainMeters = here == null || !leg.selfPowered
        ? null
        : measureDistanceMeters(
            here.latitude,
            here.longitude,
            leg.toLatitude,
            leg.toLongitude,
          );
    return SafeArea(
      top: false,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _buildLegSummary(leg, remainMeters),
            _buildLegButtons(),
            const SizedBox(height: 4),
            ..._buildStatus(context),
          ],
        ),
      ),
    );
  }

  /// 체류 중이거나 따릉이를 타는 동안에만 나오는 버튼.
  List<Widget> _buildActions() {
    final session = _session;
    return [
      if (session.staying)
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
          child: FilledButton.tonalIcon(
            onPressed: session.endStay,
            icon: const Icon(Icons.directions_walk),
            label: const Text('지금 출발'),
          ),
        ),
      if (session.canReturnBike)
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
          child: OutlinedButton.icon(
            onPressed: session.returnBikeElsewhere,
            icon: const Icon(Icons.pedal_bike),
            label: const Text('다른 대여소에 반납'),
          ),
        ),
    ];
  }

  /// 구간마다 한 줄. 지금 구간만 진하고 굵다.
  List<Polyline> _buildPolylines() {
    final tracker = _session.tracker;
    final legs = tracker.legs; // 경로 이탈 재탐색으로 갈아 낀 구간을 그린다
    final polylines = <Polyline>[];
    for (var i = 0; i < legs.length; i++) {
      final leg = legs[i];
      final points = tracker.points[i];
      final isCurrent = i == tracker.index;
      polylines.add(
        Polyline(
          points: points,
          color: isCurrent
              ? resolveModeColor(leg)
              : resolveModeColor(leg).withValues(alpha: 0.35),
          strokeWidth: isCurrent ? 8 : 4,
          pattern: leg.mode == 'WALK'
              ? const StrokePattern.dotted()
              : const StrokePattern.solid(),
        ),
      );
    }
    return polylines;
  }

  Widget _buildMap(Leg leg, LatLng? here) {
    final all = _session.tracker.points.expand((points) => points).toList();
    return FlutterMap(
      mapController: _map,
      options: MapOptions(
        initialCameraFit: CameraFit.bounds(
          bounds: LatLngBounds.fromPoints(all),
          padding: const EdgeInsets.all(32),
        ),
        onMapReady: () => _mapReady = true,
        // 손으로 지도를 옮기면 따라가기를 멈춘다. 다시 켜는 버튼은 지도 오른쪽 아래에 나온다.
        onPositionChanged: (_, hasGesture) {
          if (hasGesture && _follow) {
            setState(() => _follow = false);
          }
        },
      ),
      children: [
        TileLayer(
          urlTemplate: widget.api.tileUrlTemplate,
          tileProvider: NetworkTileProvider(headers: widget.api.tileHeaders),
          userAgentPackageName: 'kr.seoulroute.seoul_route',
          retinaMode: true,
        ),
        PolylineLayer(polylines: _buildPolylines()),
        MarkerLayer(markers: _buildMarkers(leg, here)),
        const RichAttributionWidget(
          attributions: [
            TextSourceAttribution('© VWorld(국토교통부) · OSM · 서울시 따릉이'),
          ],
        ),
      ],
    );
  }

  /// 구간 끝 깃발과, 위치를 알 때 내 위치.
  List<Marker> _buildMarkers(Leg leg, LatLng? here) {
    return [
      Marker(
        point: LatLng(leg.toLatitude, leg.toLongitude),
        width: 32,
        height: 32,
        child: const Icon(Icons.flag, color: Colors.orange, size: 28),
      ),
      if (here != null)
        Marker(
          point: here,
          width: 28,
          height: 28,
          child: const Icon(Icons.my_location, color: Colors.blue, size: 26),
        ),
    ];
  }

  Widget _buildRecenterButton(LatLng here) {
    return Positioned(
      right: 12,
      bottom: 12,
      child: FloatingActionButton.small(
        heroTag: 'recenter',
        tooltip: '내 위치로',
        onPressed: () {
          setState(() => _follow = true);
          if (_mapReady) _map.move(here, followZoom);
        },
        child: const Icon(Icons.my_location),
      ),
    );
  }

  Widget _buildLegSummary(Leg leg, double? remainMeters) {
    return ListTile(
      contentPadding: EdgeInsets.zero,
      leading: Icon(resolveModeIcon(leg), color: resolveModeColor(leg)),
      title: Text('${leg.label} · ${(leg.durationSeconds / 60).round()}분'),
      subtitle: Text(
        '${resolveLegEndpointName(widget.request, leg.fromName, leg.fromLatitude, leg.fromLongitude)} → '
        '${resolveLegEndpointName(widget.request, leg.toName, leg.toLatitude, leg.toLongitude)}'
        '${remainMeters == null ? '' : ' · 끝까지 ${remainMeters.round()}m'}'
        '${leg.bikesLabel == null ? '' : '\n${leg.bikesLabel}'}'
        '${leg.fastExitLabel == null ? '' : '\n${leg.fastExitLabel}'}',
      ),
    );
  }

  Widget _buildLegButtons() {
    final session = _session;
    final tracker = session.tracker;
    return Row(
      children: [
        OutlinedButton(
          onPressed: tracker.index > 0 && !session.ending && !session.ended
              ? session.goToPreviousLeg
              : null,
          child: const Text('이전 구간'),
        ),
        const SizedBox(width: 8),
        OutlinedButton(
          onPressed: !tracker.isLast && !session.ending && !session.ended
              ? session.goToNextLeg
              : null,
          child: const Text('다음 구간'),
        ),
        const Spacer(),
        FilledButton.icon(
          onPressed: session.ending ? null : _end,
          icon: const Icon(Icons.stop),
          label: const Text('안내 종료'),
        ),
      ],
    );
  }

  /// 활동이 구간과 다르다는 경고(있을 때)와 수집 상태 한 줄.
  List<Widget> _buildStatus(BuildContext context) {
    final session = _session;
    final up = session.uploader;
    return [
      if (session.activityMismatch)
        Text(
          '감지된 활동(${ActivityClassifier.label(session.activity)})이 이 구간과 다릅니다. '
          '구간을 넘기거나 안내를 종료하세요 — 이 동안의 샘플은 속도 학습에서 뺍니다.',
          style: TextStyle(color: Theme.of(context).colorScheme.error),
        ),
      Text(
        '${session.status} · 샘플 ${session.samples}'
        '${session.activityOn ? ' · 활동 ${ActivityClassifier.label(session.activity)}' : ''}'
        '${session.accuracyMeters == null ? '' : ' · 정확도 ${session.accuracyMeters!.round()}m'}'
        '${up == null ? '' : ' · 업로드 ${up.uploaded} · 대기 ${up.pending}'
                  '${up.failures > 0 ? ' · 실패 ${up.failures}' : ''}'}',
        style: Theme.of(context).textTheme.bodySmall,
      ),
    ];
  }
}
