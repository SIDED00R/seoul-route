import 'package:flutter/foundation.dart';

import '../api_client.dart';
import '../place/building_exit_store.dart';
import '../place/favorite_place.dart';
import '../place/place.dart';
import 'plan_request.dart';

/// 출발지와 도착지가 자주 가는 곳이고 건물을 나오는 시간을 잰 적이 있으면 그 시간을 붙인 요청. 도착지에는 그곳에서 나올 때 잰
/// 값을 그대로 쓴다. 붙일 것이 없거나 알아보지 못하면 request 를 그대로 돌려준다.
Future<PlanRequest> attachBuildingSeconds(
  ApiClient api,
  PlanRequest request, {
  BuildingExitStore store = const BuildingExitStore(),
}) async {
  try {
    if (await store.isEmpty()) return request;
    final favorites = await api.fetchFavoritePlaces();
    final records = await store.loadCurrent(favorites);
    int find(Place point) {
      final favorite = findFavoriteAt(favorites, point);
      if (favorite == null) return 0;
      final record = records
          .where((record) => record.belongsTo(favorite))
          .firstOrNull;
      return record?.typicalSeconds ?? 0;
    }

    return request.copyWithBuildingSeconds(
      originSeconds: find(request.origin),
      destinationSeconds: find(request.destination),
    );
  } catch (e) {
    // 오류 내용에 기록이 섞일 수 있어 종류만 찍는다.
    if (kDebugMode) debugPrint('building time lookup failed: ${e.runtimeType}');
    return request;
  }
}
