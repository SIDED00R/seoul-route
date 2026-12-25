import 'geo.dart' as geo;

/// 걷거나 뛰어서는 못 낼 속도로 이어서 가고 있으면 탈것 안으로 판정한다. 폰 활동 인식은 열차 안에서 타기 전 판정(걷기)에
/// 머무는 일이 잦다(실측).
class VehicleMotionDetector {
  static const _vehicleMetersPerSecond = 5.0;
  static const _maxAccuracyMeters = 100.0;

  /// 속도를 재는 표본 간격. 더 짧으면 위치 오차 여유 때문에 문턱이 올라 천천히 가는 버스를 놓치고, 더 길면 지난 이동이다.
  static const _minGap = Duration(seconds: 15);
  static const _maxGap = Duration(minutes: 3);

  /// 마지막으로 쓴 표본 두 개(오래된 순).
  final List<_Fix> _fixes = [];

  /// 표본 하나를 넣는다. 이어진 두 이동과 그 둘을 합친 이동이 모두 탈것 속도면 true. 합친 이동까지 보아 다른 곳이 한 번 찍히고
  /// 돌아온 튐을 거른다.
  bool update({
    required double latitude,
    required double longitude,
    required double accuracyMeters,
    required DateTime at,
  }) {
    if (accuracyMeters > _maxAccuracyMeters) return false;
    if (_fixes.isNotEmpty) {
      final gap = at.difference(_fixes.last.at);
      if (gap < _minGap) return false;
      if (gap > _maxGap) _fixes.clear();
    }
    final fix = _Fix(latitude, longitude, accuracyMeters, at);
    final moved =
        _fixes.length == 2 &&
        _isVehicleSpeed(_fixes[0], _fixes[1]) &&
        _isVehicleSpeed(_fixes[1], fix) &&
        _isVehicleSpeed(_fixes[0], fix);
    _fixes.add(fix);
    if (_fixes.length > 2) _fixes.removeAt(0);
    return moved;
  }

  static bool _isVehicleSpeed(_Fix from, _Fix to) {
    final movedMeters =
        geo.measureDistanceMeters(
          from.latitude,
          from.longitude,
          to.latitude,
          to.longitude,
        ) -
        (from.accuracyMeters + to.accuracyMeters);
    final seconds = to.at.difference(from.at).inMilliseconds / 1000;
    return movedMeters > _vehicleMetersPerSecond * seconds;
  }
}

class _Fix {
  const _Fix(this.latitude, this.longitude, this.accuracyMeters, this.at);

  final double latitude;
  final double longitude;
  final double accuracyMeters;
  final DateTime at;
}
