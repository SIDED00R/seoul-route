import 'geo.dart' as geo;

/// 지하철·철도로 가는 동안 계획과 다르게 움직이는 두 경우.
/// - walkedAway: 계획하지 않은 역에서 내려(환승 통로에서는 역 밖으로 나와) 걷는 중
/// - otherTrain: 계획과 다른 열차(다른 노선·반대 방향·내릴 역을 지나침)로 가는 중
enum TransitDeviation { none, walkedAway, otherTrain }

/// 지하철·철도로 가는 동안 계획과 다르게 움직이는지 위치로 판정한다. 폰 활동 인식은 판정 근거로 쓰지 않는다 —
/// 2026-11-04·10-09 운영 안내 궤적에서 열차 안 판정이 내내 UNKNOWN LOW 이거나 타기 전 WALKING 이 그대로 남아 있었다.
/// 탈것 안(riding)이면 walkedAway 를 보류만 한다(구간 넘김 보류와 같은 기준).
/// 같은 궤적에서 저장된 표본(5초로 솎음) 간격은 중앙값 6초였고, 지하 역 사이에서는 40~50초 끊겼다. 지하 위치는 역에서
/// 와이파이로 정확도 10~30m 로 잡혔고 정차 1분 안에 최대 121m 흔들렸다(정확도 8m 이하인 지하 표본은 없었다).
/// 정확도 20m 안팎으로 1~2km 뒤의 지난 역 자리가 다시 찍히기도 했다. 고가 구간(신대방)에서는 움직이는 열차도
/// 정확도 4~12m 로 잡혔다.
///
/// walkedAway — 지상 GNSS 로 보이는 표본(gnssAccuracyMeters 이하)으로 창을 연다(지하 와이파이 흔들림은 창에 들지 않는다).
/// 아래를 만족한 채 walkDuration·walkMovedMeters·walkFixes 를 넘기면 판정한다. [BikeReturnDetector] 와 같은 창 방식이다.
/// - 정확도 stepAccuracyMeters 이하 표본끼리 위치 오차를 빼고도 stepMetersPerSecond 넘게 움직이지 않았다(넘으면 창을 지운다 — 고가
///   구간에서 출발하는 열차). 걸음 검사 기준 표본과 stepGap 안의 표본은 walkedAway 에서 건너뛴다
/// - 탑승역·계획 하차역 둘 다에서 stopClearMeters 밖(그 안은 출입구↔승강장 도보라 기존 구간 넘김이 맡는다. 출입구는 승강장
///   350m 안의 것만 잇는다 — gtfs pathways)
/// - 창 시작점에서 걷는 속도(walkMetersPerSecond × 경과 + 위치 튐 여유 jitterMeters)를 넘게 오지 않았다. 판정 때는 여유 없이 걷는
///   속도 이하여야 한다
/// - 탈것 안(riding)이 아니다
///
/// otherTrain — 믿을 만한 표본(trainAccuracyMeters 이하) 중 계획 경로(지하철·철도·역 안 구간들과 지금 구간)에서 offLineMeters 넘게
/// 떨어졌고 기준점에서 그 자리까지 위치 오차(두 표본 정확도 합, 탑승역은 0)를 빼고도 평균 trainMetersPerSecond 넘게 온 표본이
/// trainHits 개 연속이면 판정한다. 기준점은 계획 경로
/// offLineMeters 안에 마지막으로 잡힌 표본이고, 아직 없으면 구간에 들어온 때의 탑승역이다(탑승역 없이 시작했으면 첫 믿을 만한
/// 표본). 걸어서는 그 속도로 경로에서 멀어질 수 없다. 지난 역 자리가 다시 찍히는 튐과 구간이 늦게 따라와 뒤 계획 구간 위에
/// 찍히는 표본은 계획 경로 위라 셈을 지운다.
///
/// 임계값은 초기값(2026-11-04, 위 궤적 2건과 그 정차·고가 구간을 늘린 합성 궤적)이다. 궤적이 모이면 재보정한다.
class TransitDeviationDetector {
  static const gnssAccuracyMeters = 8.0;
  static const stepAccuracyMeters = 30.0;
  static const stepMetersPerSecond = 3.0;

  /// 걸음 검사 표본 간격 하한. 위치 오차 여유가 간격과 무관하게 고정이라 위치 요청 간격(2초)으로 재면 문턱이 정확도
  /// 8m 기준 11m/s 까지 올라 출발하는 열차를 놓친다. 임계값을 잡은 저장 궤적과 같은 간격(TraceUploader 5초 솎음, 간격
  /// 중앙값 6초 — 2026-11-04)으로 맞춘다. 궤적이 모이면 재보정한다.
  static const stepGap = Duration(seconds: 5);
  static const stopClearMeters = 400.0;
  static const walkMetersPerSecond = 1.8;
  static const jitterMeters = 30.0;
  static const walkMovedMeters = 100.0;
  static const walkDuration = Duration(seconds: 60);
  static const walkFixes = 5;

  static const trainAccuracyMeters = 50.0;
  static const offLineMeters = 400.0;
  static const trainMetersPerSecond = 3.0;
  static const trainHits = 2;

  DateTime? _since;
  double _originLatitude = 0, _originLongitude = 0;
  int _fixes = 0;

  DateTime? _stepAt;
  double _stepLatitude = 0, _stepLongitude = 0, _stepAccuracy = 0;

  double _referenceLatitude = 0,
      _referenceLongitude = 0,
      _referenceAccuracy = 0;
  DateTime? _referenceAt;
  int _offHits = 0;

  /// 구간에 들어왔을 때 부른다. 탑승역(boardLatitude·boardLongitude)을 들어온 시각(at)의 다른 열차 판정 기준점으로 둔다. 탑승역을
  /// 주지 않으면 첫 믿을 만한 표본이 기준점이 된다.
  void start({
    required DateTime at,
    double? boardLatitude,
    double? boardLongitude,
  }) {
    _since = null;
    _stepAt = null;
    _offHits = 0;
    if (boardLatitude == null || boardLongitude == null) {
      _referenceAt = null;
      return;
    }
    _referenceLatitude = boardLatitude;
    _referenceLongitude = boardLongitude;
    _referenceAccuracy = 0;
    _referenceAt = at;
  }

  /// 표본 하나를 넣는다. pathMeters 는 계획 경로까지, boardMeters·alightMeters 는 지금 구간의 탑승역·계획 하차역까지 거리.
  /// watchWalk 가 거짓이면(내려서 걷는 구간) walkedAway 는 보지 않는다. 판정이 막 나면 그 종류를 주고 셈을 지운다.
  TransitDeviation update({
    required double latitude,
    required double longitude,
    required double accuracyMeters,
    required DateTime at,
    required double pathMeters,
    required double boardMeters,
    required double alightMeters,
    required bool riding,
    required bool watchWalk,
  }) {
    if (watchWalk &&
        _hasWalkedAway(
          latitude,
          longitude,
          accuracyMeters,
          at,
          boardMeters,
          alightMeters,
          riding,
        )) {
      _clear(latitude, longitude, accuracyMeters, at);
      return TransitDeviation.walkedAway;
    }
    if (_isOnOtherTrain(latitude, longitude, accuracyMeters, at, pathMeters)) {
      _clear(latitude, longitude, accuracyMeters, at);
      return TransitDeviation.otherTrain;
    }
    return TransitDeviation.none;
  }

  bool _hasWalkedAway(
    double latitude,
    double longitude,
    double accuracyMeters,
    DateTime at,
    double boardMeters,
    double alightMeters,
    bool riding,
  ) {
    if (accuracyMeters > stepAccuracyMeters) return false;
    final stepAt = _stepAt;
    if (stepAt != null &&
        at.isAfter(stepAt) &&
        at.difference(stepAt) < stepGap) {
      return false;
    }
    final jumped = _recordStepAndDetectJump(
      latitude,
      longitude,
      accuracyMeters,
      at,
    );
    if (jumped) {
      _since = null;
      return false;
    }
    if (accuracyMeters > gnssAccuracyMeters) return false;
    if (riding ||
        boardMeters < stopClearMeters ||
        alightMeters < stopClearMeters) {
      _since = null;
      return false;
    }
    return _hasWalkedFromOrigin(latitude, longitude, at);
  }

  bool _recordStepAndDetectJump(
    double latitude,
    double longitude,
    double accuracyMeters,
    DateTime at,
  ) {
    final stepAt = _stepAt;
    final jumped =
        stepAt != null &&
        at.isAfter(stepAt) &&
        geo.measureDistanceMeters(
                  _stepLatitude,
                  _stepLongitude,
                  latitude,
                  longitude,
                ) -
                (_stepAccuracy + accuracyMeters) >
            stepMetersPerSecond * at.difference(stepAt).inMilliseconds / 1000;
    _stepAt = at;
    _stepLatitude = latitude;
    _stepLongitude = longitude;
    _stepAccuracy = accuracyMeters;
    return jumped;
  }

  bool _hasWalkedFromOrigin(double latitude, double longitude, DateTime at) {
    final since = _since;
    final seconds = since == null
        ? 0
        : at.difference(since).inMilliseconds / 1000;
    final moved = since == null
        ? 0
        : geo.measureDistanceMeters(
            _originLatitude,
            _originLongitude,
            latitude,
            longitude,
          );
    if (since == null || moved > walkMetersPerSecond * seconds + jitterMeters) {
      _since = at;
      _originLatitude = latitude;
      _originLongitude = longitude;
      _fixes = 1;
      return false;
    }
    _fixes++;
    return seconds >= walkDuration.inSeconds &&
        moved >= walkMovedMeters &&
        moved <= walkMetersPerSecond * seconds &&
        _fixes >= walkFixes;
  }

  bool _isOnOtherTrain(
    double latitude,
    double longitude,
    double accuracyMeters,
    DateTime at,
    double pathMeters,
  ) {
    if (accuracyMeters > trainAccuracyMeters) return false;
    final referenceAt = _referenceAt;
    if (pathMeters <= offLineMeters || referenceAt == null) {
      _referenceLatitude = latitude;
      _referenceLongitude = longitude;
      _referenceAccuracy = accuracyMeters;
      _referenceAt = at;
      _offHits = 0;
      return false;
    }
    final seconds = at.difference(referenceAt).inMilliseconds / 1000;
    final moved =
        geo.measureDistanceMeters(
          _referenceLatitude,
          _referenceLongitude,
          latitude,
          longitude,
        ) -
        (_referenceAccuracy + accuracyMeters);
    if (seconds <= 0 || moved / seconds < trainMetersPerSecond) {
      _offHits = 0;
      return false;
    }
    return ++_offHits >= trainHits;
  }

  void _clear(
    double latitude,
    double longitude,
    double accuracyMeters,
    DateTime at,
  ) {
    _since = null;
    _stepAt = null;
    _referenceLatitude = latitude;
    _referenceLongitude = longitude;
    _referenceAccuracy = accuracyMeters;
    _referenceAt = at;
    _offHits = 0;
  }
}
