import 'package:latlong2/latlong.dart';

import '../../geometry.dart';
import '../../itinerary/itinerary.dart';
import '../../itinerary/leg_polyline.dart';
import 'boarding_detector.dart';

/// 안내 중 "지금 어느 구간인가"와 계획보다 밀린 시간(shift)을 정한다. 위치가 구간 끝에 닿거나 뒤 구간 경로선을 따라가거나,
/// 타러 가던 열차를 이미 타고 가면(BoardingDetector) 구간을 넘긴다. 위치를 믿을 수 없는 지하에서는 시간표로 넘긴다.
/// 사용자가 손으로 앞뒤로 옮길 수도 있다.
class LegTracker {
  /// legs 는 복사해 갖는다 — 경로 이탈 재탐색이 호출자의 Itinerary 를 바꾸지 않게.
  LegTracker(List<Leg> legs, {DateTime? now})
    : legs = List.of(legs),
      points = _decode(legs) {
    _enter(now ?? DateTime.now());
  }

  /// 디스크에 남겨 둔 안내를 이어받는다(앱이 죽었다 다시 켜진 경우). 구간과 밀린 시간은 저장된 값을 그대로 쓴다.
  LegTracker.resume(List<Leg> legs, {required int index, required this.shift})
    : legs = List.of(legs),
      points = _decode(legs),
      index = index < 0 ? 0 : (index >= legs.length ? legs.length - 1 : index);

  static List<List<LatLng>> _decode(List<Leg> legs) => [
    for (final leg in legs) resolveLegPoints(leg),
  ];

  final List<Leg> legs;

  /// 구간별 경로선. 화면도 이 값을 쓴다(폴리라인 디코딩은 생성 때 한 번만).
  final List<List<LatLng>> points;
  int index = 0;

  static const _arriveRadiusMeters = 40.0;
  // 뒤 구간 경로를 연속해서 따라갈 때 현재 구간을 넘긴다.
  static const _onRouteMeters = 25.0;
  static const _handoffAlongMeters = 40.0;
  static const _offRouteMeters = 60.0;
  static const _maxAccuracyMeters = 50.0;
  static const _requiredHandoffCount = 2;
  // 위치가 끊긴 지하 구간은 시간표로 넘긴다.
  static const _blindAfter = Duration(seconds: 20);

  int _handoffCount = 0;
  int _handoffLeg = -1;
  DateTime? _lastGoodFix;
  final BoardingDetector _boarding = BoardingDetector();
  bool _boarded = false;

  /// 마지막 구간 넘김이 이미 타고 가는 것으로 본 판정(BoardingDetector)이었다. 그 앞 도보 구간의 끝은 이미 떠난 뒤다.
  bool get boardedByPosition => _boarded;

  /// 계획 대비 밀린 시간. 구간에 늦게 들어왔으면(놓친 열차) 그만큼 뒤 구간의 예상 시각을 민다.
  Duration shift = Duration.zero;

  Leg get current => legs[index];
  List<LatLng> get currentPoints => points[index];
  bool get isLast => index >= legs.length - 1;

  /// 샘플에 붙일 수단. 도보 walk, 자전거(따릉이 포함) bicycle, 그 밖의 탑승 구간은 transit(속도 학습에서 제외).
  String get mode => _classifyMode(current);

  static String _classifyMode(Leg leg) {
    switch (leg.mode) {
      case 'WALK':
        return 'walk';
      case 'BICYCLE':
        return 'bicycle';
      default:
        return 'transit';
    }
  }

  /// 위치를 넣고 구간이 바뀌었으면 true. 마지막 구간 끝에 닿아도 index 는 마지막에 머문다.
  /// activity 는 폰 활동 인식의 보류용 활동(ActivityClassifier.resolveRidingActivity)이다.
  bool update(
    double latitude,
    double longitude, {
    double accuracyMeters = 0,
    DateTime? now,
    String activity = 'unknown',
  }) {
    final time = now ?? DateTime.now();
    if (isLast) return false;
    final good = accuracyMeters <= _maxAccuracyMeters;
    if (good) _lastGoodFix = time;
    if (good && _isAtCurrentLegEnd(latitude, longitude)) {
      if (_shouldHoldRiding(index + 1, activity)) return false;
      _goto(index + 1, time);
      return true;
    }
    final boardedAlongMeters = _measureBoardedAlongMeters(
      latitude,
      longitude,
      accuracyMeters,
      time,
    );
    if (boardedAlongMeters != null) {
      _goto(index + 1, time);
      shift = _computeBoardedShift(time, boardedAlongMeters);
      _boarded = true;
      return true;
    }
    final target = good ? _findLegOnRoute(latitude, longitude) : -1;
    if (target < 0) {
      _handoffCount = 0;
      return tick(time, activity: activity);
    }
    if (_shouldHoldRiding(target, activity)) {
      _handoffCount = 0;
      return false;
    }
    _handoffCount = target == _handoffLeg ? _handoffCount + 1 : 1;
    _handoffLeg = target;
    if (_handoffCount < _requiredHandoffCount) return false;
    _goto(target, time);
    return true;
  }

  bool _isAtCurrentLegEnd(double latitude, double longitude) =>
      measureDistanceMeters(
        latitude,
        longitude,
        current.toLatitude,
        current.toLongitude,
      ) <=
      _arriveRadiusMeters;

  /// 위치 없이 시간만 흘렀을 때도 부른다(지하에서는 표본이 아예 끊기기도 한다). 현재 구간이 지하일 수 있는 구간
  /// (대중교통·역 안 환승 통로)이고 믿을 만한 위치가 끊긴 상태에서 예상 종료 시각이 지났으면 다음 구간으로 넘긴다.
  bool tick(DateTime now, {String activity = 'unknown'}) {
    if (isLast || !(current.transitLeg || current.inStation)) return false;
    final last = _lastGoodFix;
    if (last != null && now.difference(last) < _blindAfter) return false;
    final end = DateTime.tryParse(current.end);
    if (end == null || now.isBefore(end.add(shift))) return false;
    if (_shouldHoldRiding(index + 1, activity)) return false;
    _goto(index + 1, now);
    return true;
  }

  /// 아직 탈것 안(activity == 'vehicle')이고 지금이 대중교통 구간이나 그 바로 뒤 구간(내려서 걷는 구간)이다.
  bool isRiding(String activity) =>
      activity == 'vehicle' &&
      (current.transitLeg || (index > 0 && legs[index - 1].transitLeg));

  /// isRiding 인데 대중교통이 아닌 구간으로 넘기려 하면 true. 대중교통으로, 또는 다음이 대중교통인 도보(환승 도보)로
  /// 넘기는 것은 막지 않는다.
  bool _shouldHoldRiding(int target, String activity) =>
      isRiding(activity) &&
      target < legs.length &&
      !legs[target].transitLeg &&
      !(legs[target].mode == 'WALK' &&
          target + 1 < legs.length &&
          legs[target + 1].transitLeg);

  /// 지하철·철도를 타러 가는 도보 구간이다 — 다음 구간이 지하철·철도이고 바로 앞 구간이 버스·자전거가 아니다(버스·
  /// 자전거에서 내리기 전에 구간이 먼저 넘어오면 그 탈것이 열차처럼 움직인다).
  bool get walksToBoardRail {
    if (current.mode != 'WALK' || isLast || !legs[index + 1].ridesRail) {
      return false;
    }
    if (index == 0) return true;
    final before = legs[index - 1];
    return before.mode != 'BICYCLE' &&
        !(before.transitLeg && !before.ridesRail);
  }

  /// 계획한 지하철·철도에 타 있을 수 있는 구간이다 — 지하철·철도 구간, 역 안 환승 통로, 내려서 걷는 구간(정차 중 표본이 하차역에
  /// 들어 구간이 먼저 넘어가도 열차에 남아 있을 수 있다), 타러 가는 도보 구간(역 안·열차 안에서 안내를 시작하면 첫 구간이 역 밖으로
  /// 걷는 도보다).
  bool get mayRideRail =>
      current.ridesRail ||
      current.inStation ||
      (current.mode == 'WALK' && index > 0 && legs[index - 1].ridesRail) ||
      walksToBoardRail;

  /// 지하철·철도를 타러 가는 도보 구간에서 다음 구간 열차를 이미 타고 가는 것으로 판정됐으면 판정 자리의 그 경로선 위
  /// 진행 거리, 아니면 null.
  double? _measureBoardedAlongMeters(
    double latitude,
    double longitude,
    double accuracyMeters,
    DateTime time,
  ) {
    if (!walksToBoardRail) return null;
    final projection = projectOnPolyline(
      latitude,
      longitude,
      points[index + 1],
    );
    final boarded = _boarding.update(
      latitude: latitude,
      longitude: longitude,
      accuracyMeters: accuracyMeters,
      at: time,
      lineMeters: projection.distanceMeters,
      alongMeters: projection.alongMeters,
    );
    return boarded ? projection.alongMeters : null;
  }

  /// 이미 타고 가는 것으로 판정한 지금 구간의 밀린 시간. 판정 자리(alongMeters)까지 계획상 걸리는 시간(경로선 길이 비율 ×
  /// 계획 출발~도착)만큼 앞을 그 차의 출발로 보고, 계획 출발과 다음 차 중 이미 떠난 차에서 그 시각에 가장 가까운 차를
  /// 고른다. 계획보다 이른 차면 0 이다(서버가 첫 탑승 출발을 실시간으로 늦추면 다음 차 목록이 계획 출발보다 이를 수 있다).
  Duration _computeBoardedShift(DateTime now, double alongMeters) {
    final start = DateTime.tryParse(current.start);
    final end = DateTime.tryParse(current.end);
    if (start == null || end == null) return Duration.zero;
    final totalMeters = _measureLengthMeters(currentPoints);
    final ratio = totalMeters > 0
        ? (alongMeters / totalMeters).clamp(0.0, 1.0)
        : 0.0;
    final departed = now.subtract(end.difference(start) * ratio);
    var board = start;
    for (final departure in current.nextDepartures) {
      final time = DateTime.tryParse(departure);
      if (time == null || time.isAfter(now)) continue;
      if (time.difference(departed).abs() < board.difference(departed).abs()) {
        board = time;
      }
    }
    final late = board.difference(start);
    return late.isNegative ? Duration.zero : late;
  }

  static double _measureLengthMeters(List<LatLng> points) {
    var meters = 0.0;
    for (var i = 0; i + 1 < points.length; i++) {
      meters += measureBetweenMeters(points[i], points[i + 1]);
    }
    return meters;
  }

  /// 위치가 뒤 구간 경로선 위에 있으면 그 구간 번호, 아니면 -1. 바로 다음 구간은 수단을 가리지 않는다. 그보다 뒤는
  /// 현재 구간이 지하일 수 있는 구간(대중교통·역 안 환승 통로)일 때만, 지상 구간(도보·자전거)에 한해 본다 —
  /// 지하에서 구간이 밀려 있다가 지상으로 나왔을 때 한 번에 따라잡는다.
  int _findLegOnRoute(double latitude, double longitude) {
    final offCurrent =
        current.transitLeg ||
        projectOnPolyline(latitude, longitude, currentPoints).distanceMeters >=
            _offRouteMeters;
    if (!offCurrent) return -1;
    final mayLag = current.transitLeg || current.inStation;
    for (var k = index + 1; k < legs.length; k++) {
      if (k > index + 1 && (!mayLag || legs[k].transitLeg)) continue;
      final projection = projectOnPolyline(latitude, longitude, points[k]);
      if (projection.distanceMeters <= _onRouteMeters &&
          projection.alongMeters >= _handoffAlongMeters) {
        return k;
      }
    }
    return -1;
  }

  void _goto(int k, DateTime now, {bool manual = false}) {
    index = k;
    _handoffCount = 0;
    _handoffLeg = -1;
    _boarding.reset();
    _boarded = false;
    _enter(now, riding: manual);
  }

  /// 구간에 들어온 시각으로 밀린 시간을 다시 잰다. 일찍 들어왔으면 계획대로다. 대중교통 구간에 자동으로 들어왔으면
  /// (승강장·정류장 도착) 들어온 뒤 처음 떠나는 차를 탄다고 보고, 사용자가 손으로 옮겼으면(riding) 이미 타고 있다고 보고
  /// 가장 최근에 떠난 차를 기준으로 한다 — 지하에서 화면이 늦게 따라와 누르는 경우다. 차 시각을 모르면 늦은 만큼 민다.
  void _enter(DateTime now, {bool riding = false}) {
    final start = DateTime.tryParse(current.start);
    if (start == null || !now.isAfter(start)) {
      shift = Duration.zero;
      return;
    }
    shift = now.difference(start);
    if (!current.transitLeg) return;
    DateTime? board = riding ? start : null;
    for (final departure in current.nextDepartures) {
      final time = DateTime.tryParse(departure);
      if (time == null) continue;
      if (riding) {
        if (!time.isAfter(now) && time.isAfter(board!)) {
          board = time; // 이미 떠난 차 중 가장 늦은 것
        }
      } else if (!time.isBefore(now) &&
          (board == null || time.isBefore(board))) {
        board = time; // 아직 안 떠난 차 중 가장 이른 것
      }
    }
    if (board == null) return;
    final end = DateTime.tryParse(current.end);
    // 손으로 되돌린 구간의 예상 종료가 이미 지났으면 늦은 만큼 민다.
    if (riding &&
        end != null &&
        !end.add(board.difference(start)).isAfter(now)) {
      return;
    }
    shift = board.difference(start);
  }

  /// 기다리는 차가 실시간으로 departure 에 온다. 계획보다 늦은 만큼을 밀린 시간으로 잡고, 이르면 계획대로 둔다.
  void expectDeparture(DateTime departure) {
    final start = DateTime.tryParse(current.start);
    if (start == null) return;
    final late = departure.difference(start);
    shift = late.isNegative ? Duration.zero : late;
  }

  void goToNext({DateTime? now}) {
    if (!isLast) _goto(index + 1, now ?? DateTime.now(), manual: true);
  }

  void goToPrevious({DateTime? now}) {
    if (index > 0) _goto(index - 1, now ?? DateTime.now(), manual: true);
  }

  /// 현재 구간부터 count 개를 다시 찾은 구간들로 갈아 끼운다(경로 이탈 재탐색은 1개, 따릉이를 다른 대여소에 반납했을
  /// 때는 자전거 구간과 뒤 도보 구간 2개). index 는 첫 새 구간을 가리킨 채로 둔다.
  /// 밀린 시간은 "새 구간들이 끝나는 시각 − 갈아 끼운 마지막 구간의 계획 종료" 로 다시 잡되 줄이지는 않는다.
  void replaceCurrent(List<Leg> fresh, DateTime now, {int count = 1}) {
    if (fresh.isEmpty || count < 1 || index + count > legs.length) return;
    final plannedEnd = DateTime.tryParse(legs[index + count - 1].end);
    legs.replaceRange(index, index + count, fresh);
    points.replaceRange(index, index + count, _decode(fresh));
    _handoffCount = 0;
    _handoffLeg = -1;
    _boarded = false;
    _lastGoodFix = now;
    if (plannedEnd == null) return;
    var seconds = 0.0;
    for (final leg in fresh) {
      seconds += leg.durationSeconds;
    }
    final late = now
        .add(Duration(seconds: seconds.round()))
        .difference(plannedEnd);
    if (late > shift) shift = late;
  }

  /// 남은 여정을 다시 찾은 여정의 구간들로 갈아 끼우고 index 를 첫 새 구간에 둔다(지하철에서 계획과 다르게 움직였을 때).
  /// 새 구간의 시각은 지금 기준으로 다시 잡힌 값이라 밀린 시간은 0 이다.
  void replaceRest(
    List<Leg> fresh,
    DateTime now, {

    /// 현재 구간은 마친 것으로 남기고 그 뒤를 갈아 끼운다(지하철에서 내렸다). 아니면 현재 구간부터다(다른 열차로 간다).
    bool keepCurrent = false,

    /// 이미 탄 열차가 첫 새 구간의 출발역까지 가는 선로. 그 구간 앞에 붙인다.
    List<LatLng> approach = const [],
  }) {
    if (fresh.isEmpty) return;
    if (keepCurrent) index++;
    legs.replaceRange(index, legs.length, fresh);
    points.replaceRange(index, points.length, _decode(fresh));
    points[index] = [...approach, ...points[index]];
    _handoffCount = 0;
    _handoffLeg = -1;
    _boarding.reset();
    _boarded = false;
    _lastGoodFix = now;
    shift = Duration.zero;
  }
}
