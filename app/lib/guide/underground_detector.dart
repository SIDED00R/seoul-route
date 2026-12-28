import 'package:latlong2/latlong.dart';

import 'geo.dart' as geo;

/// 폰이 지상에 있는지 지하에 있는지. 견줄 지상 기압이 아직 없거나 기압 센서가 없는 폰은 unknown 이다.
enum GroundLevel { unknown, ground, underground }

/// 기압과 위치 정확도로 지상·지하를 판정한다. 지상 GNSS 가 잡힐 때의 기압을 기준으로 두고, GNSS 가 나빠진 채 기압이
/// 기준보다 오르면 지하다. 지하에서 켜 기준이 없으면 가까운 역의 지상 기압(stationGroundHpa)과 견준다. 날씨와 지형으로도
/// 기압이 변해 깊이는 내지 않는다. 판정 조건은 docs/guide-navigation.md "지상·지하 판정" 에 있다.
class UndergroundDetector {
  /// 지상 GNSS 로 보는 정확도. 지하 와이파이 위치는 이 값을 넘는다(TransitDeviationDetector 와 같은 기준).
  static const _gnssAccuracyMeters = 8.0;

  /// 지상 GNSS 가 이어지는 동안 이만큼 움직여야 지상으로 본다. 건물 위층 창가에서도 GNSS 가 잡히지만 집 안에서는 이만큼
  /// 움직이지 않는다.
  static const _outdoorMovedMeters = 30.0;

  /// 지상 GNSS 표본이 이만큼 오지 않으면 끊긴 것이다. 지하는 끊긴 동안에만 판정하고, 지상은 끊긴 뒤 움직임을 새로 잰다.
  static const _gnssLostFor = Duration(seconds: 10);

  /// 약 5m(지하 1층) 내려간 만큼의 기압 차이. 지면 근처에서 8m 에 약 1hPa 다. 실제 지하철 기록(traces.pressure_hpa)이
  /// 모이면 다시 맞춘다.
  static const _riseHpa = 0.6;

  /// _riseHpa 가 이 시간 안에 올라야 한다. 완만한 내리막길을 걸을 때는 더 오래 걸린다.
  static const _riseWithin = Duration(seconds: 60);

  /// 폰이 지상에서 잰 기압이 없어 계산한 역 지상 기압과 견줄 때의 차이(약 10m). 폰 센서와 날씨 값의 오차가 더해져
  /// _riseHpa 보다 크게 둔다.
  static const _stationRiseHpa = 1.2;

  final List<(DateTime, double)> _recent = [];
  double? _groundHpa;

  /// 가까운 지하철역 지상의 지금 기압(날씨와 역 높이로 계산한 값). 모르면 null. 폰이 지상에서 잰 기압이 없을 때만 쓴다.
  double? stationGroundHpa;

  /// 마지막 지상 GNSS 표본의 시각. 아직 없으면 기압을 처음 잰 시각이다(막 켠 폰이 GNSS 를 잡을 시간을 준다).
  DateTime? _gnssAt;

  /// 지상 GNSS 가 이어지기 시작한 자리와, 거기서 _outdoorMovedMeters 넘게 움직였는지.
  LatLng? _outdoorFrom;
  bool _outdoor = false;
  GroundLevel _level = GroundLevel.unknown;

  GroundLevel get level => _level;

  /// 가장 최근에 잰 기압(hPa). 센서가 없거나 아직 값이 오지 않았으면 null.
  double? get pressureHpa => _recent.isEmpty ? null : _recent.last.$2;

  /// 기압은 재지만 지상·지하를 아직 몰라 stationGroundHpa 가 필요하다(지하에서 안내를 처음 켠 경우 등).
  bool get needsStationGround =>
      _level == GroundLevel.unknown && pressureHpa != null;

  /// 위치 표본을 넣는다. 지상 GNSS 가 이어지며 밖에서 움직인 것이 확인되면 지금 기압을 지상 기준으로 삼는다.
  void observePosition(LatLng here, double accuracyMeters, DateTime at) {
    if (accuracyMeters > _gnssAccuracyMeters) return;
    if (_isGnssLost(at)) {
      _outdoorFrom = null;
      _outdoor = false;
    }
    _gnssAt = at;
    final from = _outdoorFrom ??= here;
    _outdoor =
        _outdoor ||
        geo.measureDistanceMeters(
              from.latitude,
              from.longitude,
              here.latitude,
              here.longitude,
            ) >=
            _outdoorMovedMeters;
    final pressure = pressureHpa;
    if (!_outdoor || pressure == null) return;
    _groundHpa = pressure;
    _level = GroundLevel.ground;
  }

  bool _isGnssLost(DateTime at) {
    final gnssAt = _gnssAt;
    return gnssAt == null || at.difference(gnssAt) >= _gnssLostFor;
  }

  /// 기압 센서 값(hPa)을 넣는다.
  void observePressure(double pressureHpa, DateTime at) {
    _recent.add((at, pressureHpa));
    _recent.removeWhere((sample) => at.difference(sample.$1) > _riseWithin);
    _gnssAt ??= at;
    if (!_isGnssLost(at)) return;
    final groundHpa = _groundHpa, stationHpa = stationGroundHpa;
    if (groundHpa == null) {
      if (stationHpa != null && pressureHpa - stationHpa >= _stationRiseHpa) {
        _level = GroundLevel.underground;
      }
      return;
    }
    final lowest = _recent
        .map((sample) => sample.$2)
        .reduce((a, b) => a < b ? a : b);
    if (pressureHpa - groundHpa >= _riseHpa &&
        pressureHpa - lowest >= _riseHpa) {
      _level = GroundLevel.underground;
    }
  }
}
