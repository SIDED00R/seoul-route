import 'package:latlong2/latlong.dart';

import 'climb_detector.dart';
import 'geo.dart' as geo;

/// 폰이 지상에 있는지 지하에 있는지. 견줄 지상 기압이 아직 없거나 기압 센서가 없는 폰은 unknown 이다.
enum GroundLevel { unknown, ground, underground }

/// 기압과 위치 정확도로 지상·지하를 판정한다. 지상 GNSS 가 잡힐 때의 기압을 기준으로 두고, GNSS 가 나빠진 채 기압이
/// 기준보다 오르면 지하다. 지하에서 켰거나 열차에서 막 내려 기준이 없으면 가까운 역의 지상 기압(stationGroundHpa)과 견준다.
/// 판정 조건은 docs/guide-navigation.md "지상·지하 판정" 에 있다.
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

  /// 지하에서 기압이 지상 기준의 이 안(약 2.5m)으로 돌아오면 GNSS 가 나빠도 지상이다.
  static const _backUpHpa = 0.3;

  /// 폰이 지상에서 잰 기준으로 지하라고 본 뒤에는 정확한 위치가 이만큼 이어져야, 올라온 적이 없어도 지상으로 본다. 계단을
  /// 내려가는 동안에도 정확한 위치가 30m 가까이 이어진다(실측).
  static const _clearlyOutdoorMeters = 100.0;

  /// 밖에 있는 것이 확인된 자리에서 이만큼 멀어지면 땅 높이가 달라졌을 수 있어 지상 기준을 버린다. 역 안이나 지하도를 걷는 거리보다 길게 둔다.
  static const _groundValidMeters = 700.0;

  /// 멀어진 것을 볼 때 쓰는 위치의 정확도. 지하 역에서는 100m 로 잡히기도 한다.
  static const _roughAccuracyMeters = 100.0;

  /// 열차에서 내린 역의 이 안에서는 고가 승강장 위일 수 있어 지상 기준을 재지 않는다. 승강장 끝까지 걷는 거리보다 길게 둔다.
  static const _alightedStationMeters = 150.0;

  final List<(DateTime, double)> _recent = [];
  final ClimbDetector _climb = ClimbDetector();
  double? _groundHpa;

  /// 밖에 있는 것이 마지막으로 확인된 자리. 여기서 멀어지면 _groundHpa 와 stationGroundHpa 를 버린다. 다시 받지 않는
  /// stationGroundHpa 로 먼 곳을 견주지 않게 한다.
  LatLng? _groundAt;

  /// 마지막으로 열차에서 내린 역.
  LatLng? _alightedAt;

  /// 지하로 판정한 뒤 가장 높았던 기압(가장 깊은 곳). 지하가 아니면 null.
  double? _deepestHpa;

  /// 가까운 지하철역 지상의 지금 기압(날씨와 역 높이로 계산한 값). 모르면 null. 폰이 지상에서 잰 기압이 없을 때만 쓴다.
  double? stationGroundHpa;

  /// 마지막 지상 GNSS 표본의 시각. 아직 없으면 기압을 처음 잰 시각이다(막 켠 폰이 GNSS 를 잡을 시간을 준다).
  DateTime? _gnssAt;

  /// 지상 GNSS 가 이어지기 시작한 자리와, 거기서 _outdoorMovedMeters 넘게 움직였는지.
  LatLng? _outdoorFrom;
  bool _outdoor = false;
  GroundLevel _level = GroundLevel.unknown;

  GroundLevel get level => _level;

  /// 폰이 지상에서 마지막으로 잰 기압(hPa). 아직 재지 않았거나, 열차를 탔거나 멀리 와서 버렸으면 null.
  double? get groundHpa => _groundHpa;

  /// 지상에서 계단 등으로 올라와 있으면 오르기 시작한 곳의 기압(hPa), 아니면 null.
  double? get climbFootHpa => _climb.footHpa;

  /// 가장 최근에 잰 기압(hPa). 센서가 없거나 아직 값이 오지 않았으면 null.
  double? get pressureHpa => _recent.isEmpty ? null : _recent.last.$2;

  /// 지하이고, 가장 깊이 내려간 만큼의 절반보다 깊은 곳에 있는지. 들어간 곳보다 낮은 출구로 나왔는데 GNSS 가 나쁘면 level 은
  /// 지하로 남지만 이 값은 거짓이 된다.
  bool get staysBelow {
    final reference = _groundHpa ?? stationGroundHpa;
    final deepest = _deepestHpa, pressure = pressureHpa;
    if (reference == null || deepest == null || pressure == null) return false;
    return pressure - reference > (deepest - reference) / 2;
  }

  /// 기압은 재지만 지상·지하를 아직 몰라 stationGroundHpa 가 필요하다(지하에서 안내를 처음 켠 경우 등).
  bool get needsStationGround =>
      _level == GroundLevel.unknown && pressureHpa != null;

  /// 위치 표본을 넣는다. 지상 GNSS 가 이어지며 밖에서 움직인 것이 확인되면 지금 기압을 지상 기준으로 삼는다.
  void observePosition(LatLng here, double accuracyMeters, DateTime at) {
    if (accuracyMeters <= _roughAccuracyMeters) {
      _climb.observePosition(here, accuracyMeters);
      if (_isBeyond(_groundAt, here, _groundValidMeters)) {
        _groundHpa = null;
        _groundAt = null;
        stationGroundHpa = null;
      }
    }
    if (accuracyMeters > _gnssAccuracyMeters) return;
    if (isGnssLost(at)) {
      _outdoorFrom = null;
      _outdoor = false;
    }
    _gnssAt = at;
    final from = _outdoorFrom ??= here;
    _outdoor = _outdoor || _isBeyond(from, here, _outdoorMovedMeters);
    final pressure = pressureHpa, deepest = _deepestHpa;
    if (!_outdoor || pressure == null) return;
    if (_groundHpa != null &&
        deepest != null &&
        deepest - pressure < _riseHpa &&
        !_isBeyond(from, here, _clearlyOutdoorMeters)) {
      return;
    }
    _groundAt = here;
    if (_alightedAt == null ||
        _isBeyond(_alightedAt, here, _alightedStationMeters)) {
      _groundHpa = pressure;
      stationGroundHpa = null;
    }
    _surface();
  }

  /// 열차를 타고 와 alightedAt 역에서 내렸다. 땅 높이가 달라졌으므로 앞서 잰 지상 기준과 판정을 버리고 새로 시작한다.
  void forgetGround({required LatLng alightedAt}) {
    _alightedAt = alightedAt;
    _groundHpa = null;
    _groundAt = null;
    stationGroundHpa = null;
    _outdoorFrom = null;
    _outdoor = false;
    _level = GroundLevel.unknown;
    _deepestHpa = null;
    _climb.reset();
  }

  /// 올라온 곳이 고가 승강장이 아니다. 남겨 두면 그 옆 역으로 내려갈 때 지하 판정이 막힌다.
  void forgetClimb() => _climb.reset();

  static bool _isBeyond(LatLng? from, LatLng here, double meters) =>
      from != null &&
      geo.measureDistanceMeters(
            from.latitude,
            from.longitude,
            here.latitude,
            here.longitude,
          ) >=
          meters;

  void _surface() {
    _level = GroundLevel.ground;
    _deepestHpa = null;
  }

  void _descend(double pressureHpa) {
    _level = GroundLevel.underground;
    _deepestHpa = pressureHpa;
    _climb.reset();
  }

  /// 지상 GNSS 가 끊겼는지. 내리막길을 지하로 잘못 봤으면 level 이 지하여도 GNSS 는 이어질 수 있다.
  bool isGnssLost(DateTime at) {
    final gnssAt = _gnssAt;
    return gnssAt == null || at.difference(gnssAt) >= _gnssLostFor;
  }

  /// 기압 센서 값(hPa)을 넣는다.
  void observePressure(double pressureHpa, DateTime at) {
    _recent.add((at, pressureHpa));
    _recent.removeWhere((sample) => at.difference(sample.$1) > _riseWithin);
    _gnssAt ??= at;
    if (_level == GroundLevel.underground) {
      _observeBelow(pressureHpa);
      return;
    }
    if (_groundHpa != null) {
      // 올라가 있는 동안 지상 기준이 그 높이로 바뀌었을 수 있어, 내려오면 오르기 시작한 곳으로 되돌린다.
      final foot = _climb.observePressure(pressureHpa, at);
      if (foot != null) _groundHpa = foot;
      if (_climb.footHpa != null) return;
    }
    if (!isGnssLost(at)) return;
    final groundHpa = _groundHpa, stationHpa = stationGroundHpa;
    if (groundHpa == null) {
      if (stationHpa != null && pressureHpa - stationHpa >= _stationRiseHpa) {
        _descend(pressureHpa);
      }
      return;
    }
    final lowest = _recent
        .map((sample) => sample.$2)
        .reduce((a, b) => a < b ? a : b);
    if (pressureHpa - groundHpa >= _riseHpa &&
        pressureHpa - lowest >= _riseHpa) {
      _descend(pressureHpa);
    }
  }

  void _observeBelow(double pressureHpa) {
    final groundHpa = _groundHpa;
    if (groundHpa != null && pressureHpa - groundHpa <= _backUpHpa) {
      _surface();
      return;
    }
    if (pressureHpa > _deepestHpa!) _deepestHpa = pressureHpa;
  }
}
