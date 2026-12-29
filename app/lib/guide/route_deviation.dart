import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';

import '../route/itinerary.dart';
import 'bike_return.dart';
import 'geo.dart' as geo;
import 'leg_tracker.dart';
import 'off_route.dart';
import 'transit_deviation.dart';

/// 계획과 다른 움직임. offWalkRoute 는 도보 경로선을 벗어난 것, walkedAway·otherTrain 은 [TransitDeviation] 과 같고,
/// bikeReturned 는 따릉이를 계획과 다른 대여소에 반납하고 걷기 시작한 것이다.
enum RouteDeviation { none, offWalkRoute, walkedAway, otherTrain, bikeReturned }

/// 지금 구간에 맞는 이탈 판정기에 위치를 넣는다. 도보는 OffRouteDetector, 지하철·철도는 TransitDeviationDetector, 따릉이는
/// BikeReturnDetector 가 판정한다.
class RouteDeviationDetector {
  RouteDeviationDetector(this._tracker, {required this._hasVia});

  /// 경로 이탈 재탐색을 이 간격보다 자주 하지 않는다.
  static const _rerouteMinGap = Duration(minutes: 1);

  /// 다른 열차로 판정했는데 아직 다시 찾지 못했으면 이 간격으로 다시 시도한다. 서버는 역 300m 안에서만 답하므로, 역을 지나는
  /// 열차가 그 안에 있는 동안(시속 80km 에 약 27초) 두 번은 시도하게 잡았다.
  static const _otherTrainRetryGap = Duration(seconds: 10);
  static const _otherTrainRetryFor = Duration(minutes: 5);

  /// 다시 시도할 때 쓰는 위치의 정확도. 지하 역에서는 100m 로 잡히기도 한다(실측).
  static const _retryAccuracyMeters = 100.0;

  final LegTracker _tracker;
  final bool _hasVia;
  final OffRouteDetector _offRoute = OffRouteDetector();
  final BikeReturnDetector _bikeReturn = BikeReturnDetector();
  final TransitDeviationDetector _transitDeviation = TransitDeviationDetector();
  DateTime? _lastReroute;

  /// 열차 이탈로 마지막으로 다시 찾은 시각. 하차역에 선 동안 나간 도보 재탐색 때문에 하차역을 지나친 판정이 늦어지지 않게 따로
  /// 잰다.
  DateTime? _lastTransitReroute;

  /// 다른 열차로 처음 판정한 시각과 마지막으로 다시 찾은 시각. 다시 찾았거나 계획 경로로 돌아왔으면 null.
  DateTime? _otherTrainSince, _otherTrainTriedAt;

  /// 다시 찾은 여정이 시작하는 역까지 타고 가는 선로(Replan.approach). 계획 경로로 본다.
  List<LatLng> _approach = const [];

  /// 구간에 들어올 때 도보·따릉이 셈을 지우고 열차 이탈 판정의 기준점을 다시 잡는다. trustBoard 거나 마지막 위치(here)가
  /// 탑승역 offLineMeters 안이면 탑승역·지금이 기준점이고, 아니면 첫 믿을 만한 표본이다 — 역에서 먼 곳의 첫 표본들을
  /// 탑승역에서 열차 속도로 온 것으로 보지 않게. 안내를 시작·이어받았거나 손으로 구간을 옮겼을 때는 trustBoard 가 아니다.
  void startLeg(
    DateTime at, {
    required LatLng? here,
    required bool trustBoard,
  }) {
    if (!trustBoard) _otherTrainSince = null;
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
  /// 뜻이고, below 는 지하 역에 있을 수 있다(StationEntryDetector.mayBeInStation)는 뜻이다. 도보와 열차 판정이 나면 부르는 쪽이
  /// 바로 다시 찾는 것으로 보고 _rerouteMinGap 동안 도보 판정을 막는다. 열차 판정은 앞선 열차 판정만 막는다. 따릉이 반납은 이 제한을 걸지도
  /// 받지도 않는다.
  RouteDeviation update(
    Position position,
    DateTime at, {
    required bool paused,
    required bool riding,
    required bool below,
  }) {
    // 열차로 가는 중이면 걷는 사람 기준의 도보 이탈보다 먼저 판정한다.
    final transit = _checkTransitDeviation(position, at, paused, riding);
    if (transit != TransitDeviation.none) {
      return transit == TransitDeviation.otherTrain
          ? RouteDeviation.otherTrain
          : RouteDeviation.walkedAway;
    }
    if (_checkOffRoute(position, at, paused, riding || below)) {
      return RouteDeviation.offWalkRoute;
    }
    if (_checkBikeReturned(position, at, paused)) {
      return RouteDeviation.bikeReturned;
    }
    return RouteDeviation.none;
  }

  /// 다시 찾기가 실패했거나 결과가 없어 원래 경로로 이어 갈 때 도보 이탈을 처음부터 다시 센다.
  void restartWalkCount() => _offRoute.reset();

  /// 다시 찾은 여정으로 갈아 끼웠다. approach 는 그 여정이 시작하는 역까지 타고 가는 선로다(없으면 빈 목록).
  void markReplanned({required List<LatLng> approach}) {
    _otherTrainSince = null;
    _approach = approach;
  }

  /// 도보 구간에서 경로선을 벗어났는지 판정한다. 대중교통은 노선을, 자전거는 양끝 대여소를 따르므로 보지 않는다.
  /// 역 안 환승 통로도 보지 않는다 — 지하 위치는 서 있어도 이탈 기준보다 크게 흔들린다(실측). 거기서 다른 열차를 타거나
  /// 역 밖으로 나오는 것은 _checkTransitDeviation 이 맡는다. onHold 면(탈것 안이거나 지하) 셈을 지우고 기다린다.
  bool _checkOffRoute(
    Position position,
    DateTime at,
    bool paused,
    bool onHold,
  ) {
    if (paused ||
        _tracker.current.mode != 'WALK' ||
        _tracker.current.inStation) {
      return false;
    }
    if (onHold) {
      _offRoute.reset();
      return false;
    }
    final awayMeters = geo
        .projectOnPolyline(
          position.latitude,
          position.longitude,
          _tracker.currentPoints,
        )
        .distanceMeters;
    if (!_offRoute.update(awayMeters, position.accuracy)) return false;
    final last = _lastReroute;
    if (last != null && at.difference(last) < _rerouteMinGap) {
      _offRoute.reset(); // 제한에 걸려 버린 신호라 다음 표본부터 다시 센다
      return false;
    }
    _lastReroute = at;
    return true;
  }

  /// 지하철·철도 구간과 역 안 환승 통로에서 내려 걷기와 다른 열차를 판정한다. 열차에 타 있을 수 있는 앞뒤 도보 구간
  /// (afterRail, beforeRail)에서는 다른 열차만 본다. 경유지가 있는 안내는 하지 않는다 — 체류 없는 경유지는 구간에
  /// 표시가 없어 지금이 어느 경유지 앞인지 알 수 없다.
  TransitDeviation _checkTransitDeviation(
    Position position,
    DateTime at,
    bool paused,
    bool riding,
  ) {
    final leg = _tracker.current;
    final i = _tracker.index;
    final watchWalk = leg.ridesRail || leg.inStation;
    // 정차 중 표본이 하차역에 들어 구간이 먼저 넘어가도 열차에 남아 있을 수 있다.
    final afterRail =
        leg.mode == 'WALK' && i > 0 && _tracker.legs[i - 1].ridesRail;
    // 역 안·열차 안에서 안내를 시작하면 첫 구간이 역 밖으로 걷는 도보다.
    final beforeRail = _tracker.walksToBoardRail;
    if (paused || !(watchWalk || afterRail || beforeRail) || _hasVia) {
      return TransitDeviation.none;
    }
    if (_shouldRetryOtherTrain(position, at)) {
      _lastReroute = _lastTransitReroute = _otherTrainTriedAt = at;
      return TransitDeviation.otherTrain;
    }
    final deviation = _observeTransit(position, at, leg, watchWalk, riding);
    if (deviation == TransitDeviation.none) return deviation;
    final last = _lastTransitReroute;
    // 제한에 걸린 판정은 버린다(판정기는 이미 셈을 지웠다). 다음 표본부터 다시 센다.
    if (last != null && at.difference(last) < _rerouteMinGap) {
      return TransitDeviation.none;
    }
    _lastReroute = _lastTransitReroute = at;
    if (deviation == TransitDeviation.otherTrain) {
      _otherTrainSince = _otherTrainTriedAt = at;
    }
    return deviation;
  }

  /// 다른 열차로 판정한 뒤 다시 찾지 못한 채 계획 경로 밖에 있어 다시 시도할 때인지. 열차가 다음 역에 서면 움직임으로는 다시
  /// 판정되지 않으므로 위치만 본다.
  bool _shouldRetryOtherTrain(Position position, DateTime at) {
    final since = _otherTrainSince, triedAt = _otherTrainTriedAt;
    if (since == null || triedAt == null) return false;
    if (position.accuracy > _retryAccuracyMeters) return false;
    final onPlan =
        _measureRailPathMeters(position.latitude, position.longitude) <=
        TransitDeviationDetector.offLineMeters;
    if (onPlan || at.difference(since) > _otherTrainRetryFor) {
      _otherTrainSince = null;
      return false;
    }
    return at.difference(triedAt) >= _otherTrainRetryGap;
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
  /// 지난 역 자리가 다시 찍히는 튐을, 뒤 구간을 넣어야 구간이 늦게 따라온 표본을 계획 밖으로 보지 않는다. 다시 찾은 여정이
  /// 시작하는 역까지 타고 가는 선로(_approach)도 넣는다.
  double _measureRailPathMeters(double latitude, double longitude) {
    var best = geo
        .projectOnPolyline(latitude, longitude, _approach)
        .distanceMeters;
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

  /// 따릉이 구간에서 계획과 다른 대여소에 반납하고 걷기 시작했는지 판정한다. 따릉이 구간이 아니거나 멈춤(paused)이면
  /// 셈을 지운다. 안내 화면의 "다른 대여소에 반납" 버튼은 이 판정을 거치지 않는다.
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
