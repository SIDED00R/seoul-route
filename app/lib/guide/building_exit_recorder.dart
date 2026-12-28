import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import '../place/building_exit_store.dart';
import '../place/favorite_place.dart';
import '../place/place.dart';
import 'building_exit_meter.dart';
import 'geo.dart' as geo;
import 'underground_detector.dart';

/// 자주 가는 곳에서 새로 시작한 안내에서 건물을 나오는 데 걸린 시간을 한 번 재어 남긴다.
class BuildingExitRecorder {
  BuildingExitRecorder(
    this._api,
    this._origin, {
    DateTime? plannedStart,
    this._store = const BuildingExitStore(),
  }) : _meter = BuildingExitMeter(plannedStart: plannedStart);

  /// 안내를 켠 자리와 지상을 확인한 자리가 자주 가는 곳에서 이 안이어야 한다. 멀리 가서야 지상을 확인하면 땅 높이가 달라 언제
  /// 건물을 나왔는지 알 수 없다.
  static const _nearMeters = 150.0;

  /// 안내를 켠 자리로 쓸 위치의 정확도. 건물 안에서는 100m 가까이로 잡히기도 한다.
  static const _maxAccuracyMeters = 100.0;

  final ApiClient _api;
  final Place _origin;
  final BuildingExitStore _store;
  final BuildingExitMeter _meter;
  Future<List<FavoritePlace>>? _favorites;
  LatLng? _startedAt;
  bool _done = false;

  /// 기압 센서 값을 넣는다. 첫 값이 오면(센서가 있는 폰) 출발지가 자주 가는 곳인지 알아보고, 아니면 재지 않는다.
  void observePressure(double pressureHpa, DateTime at) {
    if (_done) return;
    _favorites ??= _fetchFavorites();
    _meter.observePressure(pressureHpa, at);
  }

  Future<List<FavoritePlace>> _fetchFavorites() async {
    var favorites = const <FavoritePlace>[];
    try {
      favorites = await _api.fetchFavoritePlaces();
    } catch (e) {
      // 오류 내용에 장소가 섞일 수 있어 종류만 찍는다.
      if (kDebugMode) debugPrint('favorites load failed: ${e.runtimeType}');
    }
    if (findFavoriteAt(favorites, _origin) == null) _done = true;
    return favorites;
  }

  /// 위치 표본과 그 표본까지 본 지상·지하 판정을 넣는다. 처음 지상이 확인되면 그때까지의 기압으로 잰다.
  void observePosition(LatLng here, double accuracyMeters, GroundLevel level) {
    if (_done) return;
    if (accuracyMeters <= _maxAccuracyMeters) _startedAt ??= here;
    if (level != GroundLevel.ground) return;
    _done = true;
    final seconds = _meter.measureSeconds();
    if (seconds != null) unawaited(_record(seconds, _startedAt ?? here, here));
  }

  Future<void> _record(int seconds, LatLng startedAt, LatLng outside) async {
    final favorites = await _favorites ?? const [];
    final place = findFavoriteAt(favorites, _origin);
    if (place == null ||
        !_isNear(place, startedAt) ||
        !_isNear(place, outside)) {
      return;
    }
    try {
      await _store.add(place, seconds, favorites: favorites);
    } catch (e) {
      if (kDebugMode) debugPrint('building time save failed: ${e.runtimeType}');
    }
  }

  static bool _isNear(FavoritePlace favorite, LatLng point) =>
      geo.measureDistanceMeters(
        favorite.place.latitude,
        favorite.place.longitude,
        point.latitude,
        point.longitude,
      ) <=
      _nearMeters;
}
