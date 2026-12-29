import 'package:flutter/services.dart';
import 'package:latlong2/latlong.dart';

import '../display_format.dart';
import '../itinerary/itinerary.dart';
import '../itinerary/leg_detail.dart';
import '../itinerary/leg_style.dart';
import '../settings/settings_store.dart';
import '../theme/app_colors.dart';
import 'instruction/instruction.dart';

/// 미니 지도 하나에 그릴 것. 안내가 만들어 네이티브를 거쳐 다른 Flutter 엔진의 미니 지도(guide_overlay_view.dart)로 보낸다.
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
      color: resolveMapLineColor(leg).toARGB32(),
    );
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
      color: (map['color'] as num?)?.toInt() ?? AppColors.primary.toARGB32(),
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
