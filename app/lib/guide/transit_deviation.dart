import 'geo.dart' as geo;

/// 지하철·철도로 가는 동안 계획과 다르게 움직이는 두 경우.
/// - walkedAway: 계획하지 않은 역에서 내려(환승 통로에서는 역 밖으로 나와) 걷는 중
/// - otherTrain: 계획과 다른 열차(다른 노선·반대 방향·내릴 역을 지나침)로 가는 중
enum TransitDeviation { none, walkedAway, otherTrain }

/// 지하철·철도로 가는 동안 계획과 다르게 움직이는지 위치로 판정한다. 폰 활동 인식은 열차 안에서 UNKNOWN 이나 타기 전
/// WALKING 으로 남아(실측) 판정에 쓰지 않고, 탈것 안(riding)이면 walkedAway 를 보류만 한다.
/// 판정 조건과 임계값의 근거는 docs/guide-navigation.md "지하철에서 계획과 다르게 움직일 때" 에 있다.
class TransitDeviationDetector {
  /// 지상 GNSS 로 보는 정확도. 지하 와이파이 위치는 서 있어도 흔들려 걷는 것처럼 보인다.
  static const _gnssAccuracyMeters = 8.0;
  static const _stepAccuracyMeters = 30.0;
  static const _stepMetersPerSecond = 3.0;

  /// 걸음 검사 표본 간격 하한. 위치 오차 여유가 간격과 무관하게 고정이라 위치 요청 간격(2초)으로 재면 속도 문턱이 올라
  /// 출발하는 열차를 놓친다.
  static const _stepGap = Duration(seconds: 5);

  /// 탑승역·하차역에서 이 안은 출입구와 승강장 사이 도보일 수 있어 구간 넘김에 맡긴다. 출입구는 350m 안에서 가장 가까운
  /// 승강장의 역에 붙인다(docs/gtfs-generator.md).
  static const stopClearMeters = 400.0;
  static const _walkMetersPerSecond = 1.8;
  static const _jitterMeters = 30.0;
  static const _walkMovedMeters = 100.0;
  static const _walkDuration = Duration(seconds: 60);
  static const _walkFixes = 5;

  static const trainAccuracyMeters = 50.0;
  static const offLineMeters = 400.0;
  static const trainMetersPerSecond = 3.0;
  static const trainHits = 2;

  DateTime? _since;
  double _originLatitude = 0, _originLongitude = 0;
  int _fixes = 0;

  DateTime? _stepAt;
  double _stepLatitude = 0, _stepLongitude = 0, _lastStepAccuracyMeters = 0;

  double _referenceLatitude = 0,
      _referenceLongitude = 0,
      _referenceAccuracyMeters = 0;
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
    _referenceAccuracyMeters = 0;
    _referenceAt = at;
  }

  /// 표본 하나를 넣는다. pathMeters 는 계획 경로까지, boardMeters·alightMeters 는 지금 구간의 탑승역·계획 하차역까지 거리.
  /// watchWalk 가 거짓이면(타러 가거나 내려서 걷는 구간) walkedAway 는 보지 않는다. 판정이 막 나면 그 종류를 주고 셈을 지운다.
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
    if (accuracyMeters > _stepAccuracyMeters) return false;
    final stepAt = _stepAt;
    if (stepAt != null &&
        at.isAfter(stepAt) &&
        at.difference(stepAt) < _stepGap) {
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
    if (accuracyMeters > _gnssAccuracyMeters) return false;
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
                (_lastStepAccuracyMeters + accuracyMeters) >
            _stepMetersPerSecond * at.difference(stepAt).inMilliseconds / 1000;
    _stepAt = at;
    _stepLatitude = latitude;
    _stepLongitude = longitude;
    _lastStepAccuracyMeters = accuracyMeters;
    return jumped;
  }

  bool _hasWalkedFromOrigin(double latitude, double longitude, DateTime at) {
    final since = _since;
    final seconds = since == null
        ? 0
        : at.difference(since).inMilliseconds / 1000;
    final movedMeters = since == null
        ? 0
        : geo.measureDistanceMeters(
            _originLatitude,
            _originLongitude,
            latitude,
            longitude,
          );
    if (since == null ||
        movedMeters > _walkMetersPerSecond * seconds + _jitterMeters) {
      _since = at;
      _originLatitude = latitude;
      _originLongitude = longitude;
      _fixes = 1;
      return false;
    }
    _fixes++;
    return seconds >= _walkDuration.inSeconds &&
        movedMeters >= _walkMovedMeters &&
        movedMeters <= _walkMetersPerSecond * seconds &&
        _fixes >= _walkFixes;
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
      _referenceAccuracyMeters = accuracyMeters;
      _referenceAt = at;
      _offHits = 0;
      return false;
    }
    final seconds = at.difference(referenceAt).inMilliseconds / 1000;
    final movedMeters =
        geo.measureDistanceMeters(
          _referenceLatitude,
          _referenceLongitude,
          latitude,
          longitude,
        ) -
        (_referenceAccuracyMeters + accuracyMeters);
    if (seconds <= 0 || movedMeters / seconds < trainMetersPerSecond) {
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
    _referenceAccuracyMeters = accuracyMeters;
    _referenceAt = at;
    _offHits = 0;
  }
}
