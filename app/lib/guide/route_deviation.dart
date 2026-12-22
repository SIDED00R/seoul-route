import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';

import '../route/itinerary.dart';
import 'bike_return.dart';
import 'geo.dart' as geo;
import 'leg_tracker.dart';
import 'off_route.dart';
import 'transit_deviation.dart';

/// 위치 표본 하나로 판정한 계획과 다른 움직임.
/// - offWalkRoute: 도보 구간에서 경로선을 벗어났다
/// - walkedAway: 계획하지 않은 역에서 내려(환승 통로에서는 역 밖으로 나와) 걷는 중이다
/// - otherTrain: 계획과 다른 열차로 가는 중이다
/// - bikeReturned: 따릉이를 계획과 다른 대여소에 반납하고 걷기 시작했다
enum RouteDeviation { none, offWalkRoute, walkedAway, otherTrain, bikeReturned }

/// 지금 구간에 맞는 이탈 판정기에 위치를 넣는다. 도보는 OffRouteDetector, 지하철·철도는 TransitDeviationDetector, 따릉이는
/// BikeReturnDetector 가 판정한다.
class RouteDeviationDetector {
  RouteDeviationDetector(this._tracker, {required this._hasVia});

  /// 경로 이탈 재탐색을 이 간격보다 자주 하지 않는다.
  static const _rerouteMinGap = Duration(minutes: 1);

  final LegTracker _tracker;
  final bool _hasVia;
  final OffRouteDetector _offRoute = OffRouteDetector();
  final BikeReturnDetector _bikeReturn = BikeReturnDetector();
  final TransitDeviationDetector _transitDeviation = TransitDeviationDetector();
  DateTime? _lastReroute;

  /// 구간에 들어올 때 도보·따릉이 셈을 지우고 열차 이탈 판정의 기준을 다시 잡는다. 위치·시간표로 넘어왔거나 다시
  /// 찾았으면(trustBoard) 이 구간 탑승역·지금이 기준점이다. 안내를 시작·이어받았거나 손으로 구간을 옮겼으면 마지막 위치(here)가
  /// 탑승역 offLineMeters 안일 때만 그렇고, 아니면 첫 믿을 만한 표본이 기준점이다 — 역에서 먼 곳의 첫 표본들을 탑승역에서
  /// 열차 속도로 온 것으로 보지 않게.
  void startLeg(
    DateTime at, {
    required LatLng? here,
    required bool trustBoard,
  }) {
    _offRoute.reset();
    _bikeReturn.reset();
    final leg = _tracker.current;
    final atBoard =
        trustBoard ||
        (here != null &&
            geo.measureDistanceMeters(
                  here.latitude,
                  here.longitude,
                  leg.fromLatitude,
                  leg.fromLongitude,
                ) <=
                TransitDeviationDetector.offLineMeters);
    _transitDeviation.start(
      at: at,
      boardLatitude: atBoard ? leg.fromLatitude : null,
      boardLongitude: atBoard ? leg.fromLongitude : null,
    );
  }

  /// 표본 하나를 넣는다. paused 면(재탐색·종료·도착·체류 중) 판정하지 않는다. riding 은 아직 탈것 안(LegTracker.isRiding)이라는
  /// 뜻이다. 판정이 나면 부르는 쪽이 바로 다시 찾는 것으로 보고 도보와 열차 판정을 _rerouteMinGap 동안 막는다.
  RouteDeviation update(
    Position position,
    DateTime at, {
    required bool paused,
    required bool riding,
  }) {
    // 열차로 가는 중이면 걷는 사람 기준의 도보 이탈보다 먼저 판정한다.
    final transit = _checkTransitDeviation(position, at, paused, riding);
    if (transit != TransitDeviation.none) {
      return transit == TransitDeviation.otherTrain
          ? RouteDeviation.otherTrain
          : RouteDeviation.walkedAway;
    }
    if (_checkOffRoute(position, at, paused, riding)) {
      return RouteDeviation.offWalkRoute;
    }
    if (_checkBikeReturned(position, at, paused)) {
      return RouteDeviation.bikeReturned;
    }
    return RouteDeviation.none;
  }

  /// 다시 찾기가 실패했거나 결과가 없어 원래 경로로 이어 갈 때 도보 이탈을 처음부터 다시 센다.
  void restartWalkCount() => _offRoute.reset();

  /// 도보 구간에서 경로를 벗어났으면 그 구간을 현재 위치에서 다시 찾는다. 대중교통은 정해진 노선을 따라가고
  /// 자전거는 양끝이 대여소로 묶여 있어(어디로 달리든 대여소에 반납한다) 둘 다 경로 이탈이 성립하지 않는다.
  /// 역 안 환승 통로도 보지 않는다 — 지하 위치는 정차 중에도 이탈 기준 60m 넘게 흔들린다(운영 궤적
  /// 실측). 거기서 다른 열차를 타거나 역 밖으로 나오는 것은 _checkTransitDeviation 이 맡는다.
  /// 대중교통 바로 뒤 도보 구간인데 아직 탈것 안(활동 인식 vehicle)이면 판정하지 않는다.
  bool _checkOffRoute(
    Position position,
    DateTime at,
    bool paused,
    bool riding,
  ) {
    if (paused ||
        _tracker.current.mode != 'WALK' ||
        _tracker.current.inStation) {
      return false;
    }
    if (riding) {
      _offRoute.reset();
      return false;
    }
    final away = geo
        .projectOnPolyline(
          position.latitude,
          position.longitude,
          _tracker.currentPoints,
        )
        .distanceMeters;
    if (!_offRoute.update(away, position.accuracy)) return false;
    final last = _lastReroute;
    if (last != null && at.difference(last) < _rerouteMinGap) {
      _offRoute.reset(); // 제한에 걸려 버린 신호라 다음 표본부터 다시 센다
      return false;
    }
    _lastReroute = at;
    return true;
  }

  /// 열차로 가는 동안 계획과 다르게 움직이면(다른 역에서 내려 걷거나, 다른 열차를 탔거나, 내릴 역을 지나쳤으면) 남은
  /// 여정을 지금 자리에서 다시 찾는다. 판정은 TransitDeviationDetector 로, 지하철·철도 구간과 역 안 환승 통로에서는 둘 다,
  /// 지하철·철도에서 내려서 걷는 구간에서는 다른 열차만 본다(정차 중 하차역 40m 안에 들어 구간이 먼저 넘어가도 열차에
  /// 남아 있을 수 있다). 지하철·철도를 타러 가는 도보 구간(LegTracker.walksToBoardRail)에서도 다른 열차만 본다(역 안·열차
  /// 안에서 안내를 시작하면 첫 구간이 역 밖으로 걷는 도보다). 경유지가 있는 안내는 지금이 어느 경유지 앞 구간인지 알 수
  /// 없어(체류 없는 경유지는 구간에 표시가 없다) 하지 않는다.
  TransitDeviation _checkTransitDeviation(
    Position position,
    DateTime at,
    bool paused,
    bool riding,
  ) {
    final leg = _tracker.current;
    final i = _tracker.index;
    final watchWalk = leg.ridesRail || leg.inStation;
    final afterRail =
        leg.mode == 'WALK' && i > 0 && _tracker.legs[i - 1].ridesRail;
    final beforeRail = _tracker.walksToBoardRail;
    if (paused || !(watchWalk || afterRail || beforeRail) || _hasVia) {
      return TransitDeviation.none;
    }
    final deviation = _observeTransit(position, at, leg, watchWalk, riding);
    if (deviation == TransitDeviation.none) return deviation;
    final last = _lastReroute;
    // 제한에 걸린 판정은 버린다(판정기는 이미 셈을 지웠다). 다음 표본부터 다시 센다.
    if (last != null && at.difference(last) < _rerouteMinGap) {
      return TransitDeviation.none;
    }
    _lastReroute = at;
    return deviation;
  }

  /// 위치 표본 하나를 열차 이탈 판정기에 넣는다. leg 는 지금 구간이다.
  TransitDeviation _observeTransit(
    Position position,
    DateTime at,
    Leg leg,
    bool watchWalk,
    bool riding,
  ) {
    return _transitDeviation.update(
      latitude: position.latitude,
      longitude: position.longitude,
      accuracyMeters: position.accuracy,
      at: at,
      pathMeters: _measureRailPathMeters(position.latitude, position.longitude),
      boardMeters: geo.measureDistanceMeters(
        position.latitude,
        position.longitude,
        leg.fromLatitude,
        leg.fromLongitude,
      ),
      alightMeters: geo.measureDistanceMeters(
        position.latitude,
        position.longitude,
        leg.toLatitude,
        leg.toLongitude,
      ),
      riding: riding,
      watchWalk: watchWalk,
    );
  }

  /// 계획 경로까지 거리 — 지금 구간과 여정의 모든 지하철·철도·역 안 구간 경로선 중 가장 가까운 것. 지난 구간을 넣어야
  /// 지난 역 자리가 다시 찍히는 튐을, 뒤 구간을 넣어야 구간이 늦게 따라온 표본을 계획 밖으로 보지 않는다.
  double _measureRailPathMeters(double latitude, double longitude) {
    var best = double.infinity;
    for (var k = 0; k < _tracker.legs.length; k++) {
      final leg = _tracker.legs[k];
      if (k != _tracker.index && !leg.ridesRail && !leg.inStation) continue;
      final meters = geo
          .projectOnPolyline(latitude, longitude, _tracker.points[k])
          .distanceMeters;
      if (meters < best) best = meters;
    }
    return best;
  }

  /// 따릉이 구간에서 계획과 다른 대여소에 반납하고 걷기 시작한 것으로 보이면 자전거 구간과 뒤 도보 구간을 걸어가는
  /// 경로로 갈아 끼운다. 판정은 BikeReturnDetector. 자동 판정 없이도 안내 화면의 "다른 대여소에 반납" 으로 바로 한다.
  bool _checkBikeReturned(Position position, DateTime at, bool paused) {
    if (paused || _tracker.current.mode != 'BICYCLE') {
      _bikeReturn.reset();
      return false;
    }
    final leg = _tracker.current;
    return _bikeReturn.update(
      latitude: position.latitude,
      longitude: position.longitude,
      stationMeters: geo.measureDistanceMeters(
        position.latitude,
        position.longitude,
        leg.toLatitude,
        leg.toLongitude,
      ),
      routeMeters: geo
          .projectOnPolyline(
            position.latitude,
            position.longitude,
            _tracker.currentPoints,
          )
          .distanceMeters,
      speedMetersPerSecond: position.speed,
      accuracyMeters: position.accuracy,
      at: at,
    );
  }
}
