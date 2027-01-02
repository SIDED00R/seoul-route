import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../itinerary/itinerary.dart';
import '../plan/plan_request.dart';

/// 나갈 시각을 알릴 경로 하나.
class DepartureAlarm {
  const DepartureAlarm({
    required this.request,
    required this.itinerary,
    required this.leaveAt,
  });

  /// 여정의 출발 시각을 읽을 수 없으면 null.
  static DepartureAlarm? create(PlanRequest request, Itinerary itinerary) {
    final leaveAt = DateTime.tryParse(itinerary.start);
    return leaveAt == null
        ? null
        : DepartureAlarm(
            request: request,
            itinerary: itinerary,
            leaveAt: leaveAt,
          );
  }

  /// 나갈 시각보다 이만큼 먼저 알린다.
  static const leadMinutes = 5;

  /// 나갈 시각이 이만큼 지나면 치운다. 그때까지는 알림이나 홈에서 경로를 열 수 있다.
  static const _keepAfterLeaving = Duration(minutes: 30);

  final PlanRequest request;
  final Itinerary itinerary;

  /// 나갈 시각. 건물을 나오는 시간이 들어 있으면 그만큼 이르다.
  final DateTime leaveAt;

  DateTime get ringAt => leaveAt.subtract(const Duration(minutes: leadMinutes));

  bool canRing(DateTime now) => ringAt.isAfter(now);
  bool isExpired(DateTime now) => leaveAt.add(_keepAfterLeaving).isBefore(now);

  String get destinationName => request.destination.name;
}

/// 걸어 둔 나갈 시각 알림. 하나만 두며 새로 걸면 앞 것을 대신한다. 알리는 일은 안드로이드 쪽 DepartureAlarm.kt 가 하고, 여기는
/// 알림을 눌렀을 때 열 경로를 남겨 둔다.
class DepartureAlarms {
  DepartureAlarms._();

  static final DepartureAlarms instance = DepartureAlarms._();

  static const _channel = MethodChannel('seoul_route/departure_alarm');
  static const _key = 'departure_alarm';

  /// 걸어 둔 알림. 없으면 null. 화면은 이 값을 듣는다.
  final ValueNotifier<DepartureAlarm?> current = ValueNotifier(null);

  /// 저장된 알림을 읽는다.
  Future<void> load() async {
    final preferences = await SharedPreferences.getInstance();
    final raw = preferences.getString(_key);
    if (raw == null) return;
    try {
      final saved = jsonDecode(raw) as Map<String, dynamic>;
      current.value = DepartureAlarm.create(
        PlanRequest.fromJson(saved['request'] as Map<String, dynamic>),
        Itinerary.fromJson(saved['itinerary'] as Map<String, dynamic>),
      );
    } catch (e) {
      if (kDebugMode) debugPrint('departure alarm restore failed: $e');
      await preferences.remove(_key); // 형식이 바뀌었거나 깨진 값
    }
    await dropExpired();
  }

  Future<void> set(DepartureAlarm alarm) async {
    final itinerary = alarm.itinerary;
    final preferences = await SharedPreferences.getInstance();
    await preferences.setString(
      _key,
      jsonEncode({
        'request': alarm.request.toJson(),
        'itinerary': itinerary.raw,
      }),
    );
    await _channel.invokeMethod<void>('schedule', {
      'ring_at': alarm.ringAt.millisecondsSinceEpoch,
      'leave_at': alarm.leaveAt.millisecondsSinceEpoch,
      'title': '${itinerary.startClock}에 나가세요',
      'text': '${alarm.destinationName} ${itinerary.endClock} 도착. 누르면 경로를 엽니다.',
    });
    current.value = alarm;
  }

  Future<void> cancel() async {
    current.value = null;
    await (await SharedPreferences.getInstance()).remove(_key);
    await _channel.invokeMethod<void>('cancel');
  }

  /// itinerary 로 나섰으니 그 여정에 건 알림이면 끈다.
  Future<void> cancelDeparted(Itinerary itinerary) async {
    if (identical(current.value?.itinerary, itinerary)) await cancel();
  }

  /// 나갈 시각이 한참 지난 알림을 치운다.
  Future<void> dropExpired() async {
    if (current.value?.isExpired(DateTime.now()) ?? false) await cancel();
  }

  /// 알림을 눌러 앱이 열릴 때마다 open 을 부른다. 이미 알림으로 열렸으면 바로 부른다.
  Future<void> listenOpened(VoidCallback open) async {
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'opened') open();
    });
    try {
      if (await _channel.invokeMethod<bool>('takeOpened') ?? false) open();
    } on MissingPluginException {
      // 테스트나 다른 플랫폼에는 알림이 없다
    }
  }
}
