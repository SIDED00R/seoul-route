import 'package:latlong2/latlong.dart';

import '../route/itinerary.dart';
import 'geo.dart' as geo;

/// 지하철·철도 구간에서 아직 탑승역에 있는지(열차를 기다리는 중), 열차를 타고 가는 중인지 판정한다. 위치가 끊긴 지하에서는
/// 시간표로 본다.
class TrainWait {
  /// 위치 오차를 빼고도 탑승역에서 이만큼 떨어졌으면 열차로 떠난 것이다. 10칸 열차 길이 200m 보다 길게 잡았다.
  static const _leftStationMeters = 250.0;
  static const _maxAccuracyMeters = 100.0;

  /// 위치가 이만큼 끊기고 계획한 열차가 떠난 지 _departedMargin 이 지나면 탄 것으로 본다.
  static const _blindAfter = Duration(seconds: 20);
  static const _departedMargin = Duration(seconds: 30);

  Leg? _leg;
  bool _waiting = false;
  bool _mustArrive = false;
  DateTime? _lastFixAt;

  bool get waiting => _waiting;

  /// 구간에 들어왔을 때 부른다. riding 은 그 열차를 이미 타고 있다는 뜻이고, mustArrive 는 다른 열차로 탑승역까지 가는 중이라
  /// 탑승역에 닿기 전의 위치로는 떠났다고 보지 않는다는 뜻이다.
  void enter(Leg leg, {required bool riding, bool mustArrive = false}) {
    _leg = leg;
    _waiting = leg.ridesRail && !riding;
    _mustArrive = mustArrive;
    _lastFixAt = null;
  }

  /// 위치 표본을 넣는다.
  void update(LatLng here, double accuracyMeters, DateTime at) {
    if (!_waiting || accuracyMeters > _maxAccuracyMeters) return;
    _lastFixAt = at;
    if (!isAway(_leg!, here, accuracyMeters)) {
      _mustArrive = false;
    } else if (!_mustArrive) {
      _waiting = false;
    }
  }

  /// 위치 없이 시간만 흘렀을 때 부른다. shift 는 계획보다 밀린 시간이다.
  void tick(DateTime at, Duration shift) {
    if (!_waiting) return;
    final last = _lastFixAt;
    if (last != null && at.difference(last) < _blindAfter) return;
    final start = DateTime.tryParse(_leg!.start);
    if (start != null && at.isAfter(start.add(shift + _departedMargin))) {
      _waiting = false;
    }
  }

  /// here 가 leg 의 탑승역을 벗어난 곳인지.
  static bool isAway(Leg leg, LatLng here, double accuracyMeters) =>
      geo.measureDistanceMeters(
            here.latitude,
            here.longitude,
            leg.fromLatitude,
            leg.fromLongitude,
          ) -
          accuracyMeters >
      _leftStationMeters;
}
