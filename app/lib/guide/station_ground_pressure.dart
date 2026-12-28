import 'package:flutter/foundation.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';

/// 가까운 지하철역 지상의 기압을 주기적으로 물어 둔다. 지하에서 안내를 처음 켜 폰이 지상에서 잰 기압이 없을 때 쓴다.
class StationGroundPressure {
  StationGroundPressure(this._api, this._readClock);

  /// 열차로 다음 역에 가는 시간보다 길지 않게 둔다(길면 앞 역의 값과 견준다). 서버는 날씨를 15분 동안 다시 묻지 않는다.
  static const _refreshGap = Duration(minutes: 1);

  /// 이보다 나쁜 위치로는 다른 역을 고를 수 있어 묻지 않는다. 지하 역에서는 100m 로 잡히기도 한다.
  static const _maxAccuracyMeters = 100.0;

  final ApiClient _api;
  final DateTime Function() _readClock;
  DateTime? _triedAt;

  /// 마지막으로 받은 값(hPa). 근처에 높이를 아는 역이 없거나 받지 못했으면 null.
  double? hpa;

  /// here 에서 가까운 역의 값을 다시 받는다. 위치가 부정확하거나 앞서 물은 지 _refreshGap 이 안 됐으면 묻지 않는다.
  Future<void> refresh(LatLng here, double accuracyMeters) async {
    if (accuracyMeters > _maxAccuracyMeters) return;
    final now = _readClock(), triedAt = _triedAt;
    if (triedAt != null && now.difference(triedAt) < _refreshGap) return;
    _triedAt = now;
    try {
      hpa = await _api.fetchStationGroundPressure(
        here.latitude,
        here.longitude,
      );
    } catch (e) {
      // 화면 표시에만 쓰는 값이라 못 받으면 판정하지 않는다.
      if (kDebugMode) debugPrint('station ground pressure failed: $e');
      hpa = null;
    }
  }
}
