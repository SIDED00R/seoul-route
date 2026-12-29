import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'favorite_place.dart';

/// 자주 가는 곳 하나에서 건물을 나오는 데 걸린 시간(초, 오래된 것부터). 좌표는 잴 때의 것이다.
class BuildingExitRecord {
  const BuildingExitRecord({
    required this.favoriteId,
    required this.latitude,
    required this.longitude,
    required this.seconds,
  });

  factory BuildingExitRecord.fromJson(Map<String, dynamic> json) =>
      BuildingExitRecord(
        favoriteId: json['favorite_id'] as String,
        latitude: (json['latitude'] as num).toDouble(),
        longitude: (json['longitude'] as num).toDouble(),
        seconds: (json['seconds'] as List<dynamic>).cast<int>(),
      );

  final String favoriteId;
  final double latitude;
  final double longitude;
  final List<int> seconds;

  /// 가운데 값. 짝수면 둘 중 긴 쪽이다(짧게 잡으면 차를 놓친다).
  int get typicalSeconds => ([...seconds]..sort())[seconds.length ~/ 2];

  /// favorite 에서 잰 기록이다. 자주 가는 곳의 위치를 바꿨으면 옛 건물의 기록이라 아니다.
  bool belongsTo(FavoritePlace favorite) =>
      favoriteId == favorite.id &&
      latitude == favorite.place.latitude &&
      longitude == favorite.place.longitude;

  Map<String, dynamic> toJson() => {
    'favorite_id': favoriteId,
    'latitude': latitude,
    'longitude': longitude,
    'seconds': seconds,
  };
}

/// 건물을 나오는 데 걸린 시간을 폰에만 남긴다. 층을 짐작하게 하는 값이라 서버에 쌓거나 로그에 찍지 않는다.
class BuildingExitStore {
  const BuildingExitStore();

  static const _key = 'building_exit_times';
  static const _keptCount = 5;

  Future<bool> isEmpty() async =>
      !(await SharedPreferences.getInstance()).containsKey(_key);

  /// favorites(지금 계정의 자주 가는 곳)의 기록만 돌려주고 나머지는 지운다. 지웠거나 위치를 바꾼 곳, 다른 계정의 곳이 지워진다.
  Future<List<BuildingExitRecord>> loadCurrent(
    List<FavoritePlace> favorites,
  ) async {
    final records = _decode(
      (await SharedPreferences.getInstance()).getString(_key),
    );
    final current = records
        .where((record) => favorites.any(record.belongsTo))
        .toList();
    if (current.length != records.length) await _save(current);
    return current;
  }

  /// place 에서 잰 시간을 더하고 최근 _keptCount 번만 남긴다. favorites 는 loadCurrent 와 같다.
  Future<void> add(
    FavoritePlace place,
    int seconds, {
    required List<FavoritePlace> favorites,
  }) async {
    final records = await loadCurrent(favorites);
    final before = records.where((record) => record.belongsTo(place));
    final all = [...before.expand((record) => record.seconds), seconds];
    await _save([
      ...records.where((record) => !record.belongsTo(place)),
      BuildingExitRecord(
        favoriteId: place.id,
        latitude: place.place.latitude,
        longitude: place.place.longitude,
        seconds: all.length > _keptCount
            ? all.sublist(all.length - _keptCount)
            : all,
      ),
    ]);
  }

  Future<void> clear() async =>
      (await SharedPreferences.getInstance()).remove(_key);

  static List<BuildingExitRecord> _decode(String? raw) {
    if (raw == null) return const [];
    try {
      return [
        for (final record in jsonDecode(raw) as List<dynamic>)
          BuildingExitRecord.fromJson(record as Map<String, dynamic>),
      ];
    } catch (e) {
      // 읽을 수 없는 값은 버리고 다시 잰다. 예외 원문에는 저장한 좌표가 섞인다.
      if (kDebugMode) debugPrint('building exit read failed: ${e.runtimeType}');
      return const [];
    }
  }

  Future<void> _save(List<BuildingExitRecord> records) async {
    if (records.isEmpty) return clear();
    await (await SharedPreferences.getInstance()).setString(
      _key,
      jsonEncode([for (final record in records) record.toJson()]),
    );
  }
}
