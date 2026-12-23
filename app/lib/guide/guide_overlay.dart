import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../route/clock.dart';
import '../route/itinerary.dart';
import '../route/leg_detail.dart';
import '../settings/settings_store.dart';
import 'instruction.dart';

class GuideOverlaySnapshot {
  const GuideOverlaySnapshot({
    required this.baseUrl,
    required this.token,
    required this.points,
    required this.here,
    required this.turn,
    required this.turnDirection,
    required this.now,
    required this.next,
    required this.remainMinutes,
    required this.arrival,
    required this.color,
  });

  /// 지금 구간의 내용. turn 은 도보·자전거면 다음 회전점이나 횡단보도이고, 둘 다 없거나 대중교통이면 구간 끝이다.
  /// turnDirection 은 횡단보도면 CROSSWALK, 구간 끝이면 빈 문자열이다.
  factory GuideOverlaySnapshot.fromLeg(
    Leg leg, {
    required String baseUrl,
    required String token,
    required List<LatLng> points,
    required int stepIndex,
    required LatLng? here,
    required Instruction instruction,
    required int remainMinutes,
    required DateTime? arrival,
  }) {
    WalkStep? turnStep;
    if (!leg.transitLeg && leg.steps.isNotEmpty) {
      final index = findNextTurnStepIndex(leg.steps, stepIndex);
      if (index >= 0) turnStep = leg.steps[index];
    }
    return GuideOverlaySnapshot(
      baseUrl: baseUrl,
      token: token,
      points: points,
      here: here,
      turn: turnStep == null
          ? LatLng(leg.toLatitude, leg.toLongitude)
          : LatLng(turnStep.latitude, turnStep.longitude),
      turnDirection: turnStep != null && turnStep.crosswalk
          ? 'CROSSWALK'
          : turnStep?.direction ?? '',
      now: instruction.now,
      next: instruction.next,
      remainMinutes: remainMinutes,
      arrival: arrival == null ? '' : formatClock(arrival.toLocal()),
      color: _pickLegColor(leg),
    );
  }

  /// 노선 색(불투명). 없으면 수단별 기본 색이다.
  static int _pickLegColor(Leg leg) {
    final color = int.tryParse(leg.color, radix: 16);
    if (color != null) return 0xFF000000 | color;
    return switch (leg.mode) {
      'WALK' => 0xFF616161,
      'BICYCLE' => 0xFF2E7D32,
      'BUS' => 0xFF1565C0,
      'SUBWAY' || 'RAIL' => 0xFFD84315,
      _ => 0xFF6A1B9A,
    };
  }

  final String baseUrl;
  final String token;
  final List<LatLng> points;
  final LatLng? here;
  final LatLng? turn;
  final String turnDirection;
  final String now;
  final String next;
  final int remainMinutes;
  final String arrival;
  final int color;

  Map<String, dynamic> toMap() => {
    'base_url': baseUrl,
    'token': token,
    'points': [
      for (final point in points) [point.latitude, point.longitude],
    ],
    if (here != null) 'here': [here!.latitude, here!.longitude],
    if (turn != null) 'turn': [turn!.latitude, turn!.longitude],
    'turn_direction': turnDirection,
    'now': now,
    'next': next,
    'remain_minutes': remainMinutes,
    'eta': arrival,
    'color': color,
  };

  factory GuideOverlaySnapshot.fromMap(Map<dynamic, dynamic> map) {
    LatLng? parsePoint(dynamic value) {
      if (value is! List || value.length < 2) return null;
      return LatLng((value[0] as num).toDouble(), (value[1] as num).toDouble());
    }

    return GuideOverlaySnapshot(
      baseUrl: map['base_url'] as String? ?? '',
      token: map['token'] as String? ?? '',
      points: (map['points'] as List<dynamic>? ?? const [])
          .map(parsePoint)
          .whereType<LatLng>()
          .toList(),
      here: parsePoint(map['here']),
      turn: parsePoint(map['turn']),
      turnDirection: map['turn_direction'] as String? ?? '',
      now: map['now'] as String? ?? '',
      next: map['next'] as String? ?? '',
      remainMinutes: (map['remain_minutes'] as num?)?.toInt() ?? 0,
      arrival: map['eta'] as String? ?? '',
      color: (map['color'] as num?)?.toInt() ?? 0xFF00695C,
    );
  }
}

class GuideOverlayPlatform {
  static const _channel = MethodChannel('seoul_route/guide_overlay');

  static Future<bool> requestPermission() async {
    try {
      return await _channel.invokeMethod<bool>('requestPermission') ?? false;
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  /// [opacity] 는 창 불투명도(Settings.overlayOpacity). 네이티브가 기기 터치 상한으로 한 번 더 자른다.
  /// 켤 때 네이티브→앱 호출(미니 지도 손잡이 슬라이더의 값)을 받을 핸들러도 건다.
  static Future<void> setEnabled(bool enabled, {double? opacity}) async {
    if (enabled) _channel.setMethodCallHandler(_onPlatformCall);
    try {
      await _channel.invokeMethod<void>('setEnabled', {
        'enabled': enabled,
        'opacity': ?opacity,
      });
    } on MissingPluginException {
      // Android 외 플랫폼·테스트에서는 오버레이 없이 안내한다.
    } on PlatformException {
      // 오버레이 실패가 안내를 중단시키지 않는다.
    }
  }

  /// 네이티브 손잡이 슬라이더에서 손을 뗀 값(opacityChanged)을 설정에 저장한다. 미니 지도에는 이미 반영돼 있다.
  static Future<void> _onPlatformCall(MethodCall call) async {
    if (call.method != 'opacityChanged' || call.arguments is! num) return;
    await SettingsStore.saveOverlayOpacity((call.arguments as num).toDouble());
  }

  /// 떠 있는 창에도 바로 적용된다(설정 슬라이더가 부른다).
  static Future<void> setOpacity(double opacity) async {
    try {
      await _channel.invokeMethod<void>('setOpacity', {'opacity': opacity});
    } on MissingPluginException {
      // 오버레이 없음
    } on PlatformException {
      // 오버레이 없음
    }
  }

  static Future<void> update(GuideOverlaySnapshot snapshot) async {
    try {
      await _channel.invokeMethod<void>('update', snapshot.toMap());
    } on MissingPluginException {
      // 오버레이 없이 안내
    } on PlatformException {
      // 오버레이 없이 안내
    }
  }

  static Future<void> stop() => setEnabled(false);
}

void runGuideOverlay() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const _GuideOverlayApplication());
}

class _GuideOverlayApplication extends StatelessWidget {
  const _GuideOverlayApplication();

  @override
  Widget build(BuildContext context) => MaterialApp(
    debugShowCheckedModeBanner: false,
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
          TileLayer(
            urlTemplate: '${snapshot.baseUrl}/tiles/{z}/{x}/{y}.png',
            tileProvider: NetworkTileProvider(
              headers: {'Authorization': 'Bearer ${snapshot.token}'},
            ),
            userAgentPackageName: 'kr.seoulroute.seoul_route',
            retinaMode: true,
          ),
        if (snapshot.points.length > 1)
          PolylineLayer(
            polylines: [
              Polyline(
                points: snapshot.points,
                color: Color(snapshot.color),
                strokeWidth: 7,
              ),
            ],
          ),
        MarkerLayer(markers: _buildMarkers(snapshot)),
        const RichAttributionWidget(
          attributions: [TextSourceAttribution('© VWorld · OSM · 서울시')],
        ),
      ],
    );
  }

  /// 다음 회전점과 내 위치. 아는 것만 찍는다.
  List<Marker> _buildMarkers(GuideOverlaySnapshot snapshot) {
    return [
      if (snapshot.turn != null)
        Marker(
          point: snapshot.turn!,
          width: 28,
          height: 28,
          child: Icon(
            _selectTurnIcon(snapshot.turnDirection),
            color: Colors.orange,
            size: 26,
          ),
        ),
      if (snapshot.here != null)
        Marker(
          point: snapshot.here!,
          width: 28,
          height: 28,
          child: const Icon(Icons.my_location, color: Colors.blue, size: 25),
        ),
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
          Icon(Icons.navigation, color: Color(snapshot.color), size: 26),
          const SizedBox(width: 10),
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
