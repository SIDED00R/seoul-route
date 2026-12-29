import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../itinerary/itinerary.dart';
import '../plan/plan_request.dart';

/// 진행 중인 안내 한 건. 이어받는 데 필요한 것만 담는다 — 서버 trip, 요청·여정 원본, 지금 구간과 밀린 시간.
class GuideSnapshot {
  const GuideSnapshot({
    required this.tripId,
    required this.request,
    required this.itinerary,
    required this.legs,
    required this.legIndex,
    required this.shift,
    required this.startedAt,
    this.stayUntil,
    this.arrival,
  });

  final String tripId;
  final PlanRequest request;
  final Itinerary itinerary;

  /// 지금 따라가는 구간 목록. 경로 이탈 재탐색으로 갈아 낀 구간이 들어 있어 itinerary.legs 와 다를 수 있다.
  final List<Leg> legs;
  final int legIndex;
  final Duration shift;
  final DateTime startedAt;

  /// 경유지 체류가 끝나는 시각. 체류 중이 아니면 null.
  final DateTime? stayUntil;

  /// 밀린 시간을 더하기 전의 도착 예정 시각. 남은 여정을 통째로 다시 찾았으면 그 여정의 도착이고, 아니면 null 이라
  /// itinerary.end 를 쓴다.
  final DateTime? arrival;

  Map<String, dynamic> toJson() => {
    'trip_id': tripId,
    'request': request.toJson(),
    'itinerary': itinerary.raw,
    'legs': [for (final leg in legs) leg.raw],
    'leg_index': legIndex,
    'shift_seconds': shift.inSeconds,
    'started_at': startedAt.toIso8601String(),
    if (stayUntil != null) 'stay_until': stayUntil!.toIso8601String(),
    if (arrival != null) 'eta': arrival!.toIso8601String(),
  };

  factory GuideSnapshot.fromJson(Map<String, dynamic> json) => GuideSnapshot(
    tripId: json['trip_id'] as String,
    request: PlanRequest.fromJson(json['request'] as Map<String, dynamic>),
    itinerary: Itinerary.fromJson(json['itinerary'] as Map<String, dynamic>),
    legs: [
      for (final leg in (json['legs'] as List<dynamic>))
        Leg.fromJson(leg as Map<String, dynamic>),
    ],
    legIndex: (json['leg_index'] as num).toInt(),
    shift: Duration(seconds: (json['shift_seconds'] as num).toInt()),
    startedAt: DateTime.parse(json['started_at'] as String),
    stayUntil: DateTime.tryParse((json['stay_until'] as String?) ?? ''),
    arrival: DateTime.tryParse((json['eta'] as String?) ?? ''),
  );
}

/// 진행 중인 안내를 디스크에 둔다. 앱이 죽어도(시스템 정리·강제 종료) 다시 켤 때 같은 안내를 이어받는다.
/// 한 번에 하나뿐이라 키도 하나다 — 새 안내를 저장하면 앞 것을 덮는다.
class GuideStore {
  const GuideStore();

  static const _key = 'active_guide';

  /// 시작한 지 이보다 오래된 안내는 되살리지 않는다. 서버가 조용한 trip 을 닫는 기준(backend speed.StaleAfter)과 같은
  /// 값이다. 서버는 마지막 표본부터, 여기는 시작 시각부터 세므로 기한 안이면 서버가 그 trip 을 닫았을 수 없다.
  static const _maxAge = Duration(hours: 6);

  Future<void> save(GuideSnapshot snapshot) async {
    try {
      final preferences = await SharedPreferences.getInstance();
      await preferences.setString(_key, jsonEncode(snapshot.toJson()));
    } catch (e) {
      if (kDebugMode) debugPrint('guide save failed: $e');
      // 저장에 실패해도 안내는 이어간다(앱이 죽었을 때 이어받지 못할 뿐이다)
    }
  }

  /// 남아 있는 안내. 없거나 너무 오래됐거나 읽을 수 없으면 null 이고 그 값은 지운다.
  Future<GuideSnapshot?> load({DateTime? now}) async {
    final SharedPreferences preferences;
    try {
      preferences = await SharedPreferences.getInstance();
    } catch (e) {
      if (kDebugMode) debugPrint('guide store open failed: $e');
      return null; // 플러그인 없음(테스트·다른 플랫폼)
    }
    final raw = preferences.getString(_key);
    if (raw == null) return null;
    GuideSnapshot snapshot;
    try {
      snapshot = GuideSnapshot.fromJson(
        jsonDecode(raw) as Map<String, dynamic>,
      );
    } catch (e) {
      if (kDebugMode) debugPrint('guide restore failed: $e');
      await preferences.remove(_key); // 형식이 바뀌었거나 깨진 값
      return null;
    }
    if ((now ?? DateTime.now()).difference(snapshot.startedAt) > _maxAge) {
      await preferences.remove(_key);
      return null;
    }
    return snapshot;
  }

  Future<void> clear() async {
    try {
      await (await SharedPreferences.getInstance()).remove(_key);
    } catch (e) {
      // 지우지 못해도 안내는 끝낸다. 시작 6시간 안이면 다음 실행에서 되살아날 수 있다
      if (kDebugMode) debugPrint('guide clear failed: $e');
    }
  }
}
