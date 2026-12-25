/// 폰 활동 인식(안드로이드 Activity Recognition) 판정이 _hold 이상 이어질 때만 현재 활동으로 확정한다.
/// 플러그인(flutter_activity_recognition 4.0.0)은 판정이 바뀔 때만 이벤트를 준다. 그래서 observe 는 후보와 시작 시각만
/// 적고, 주기적으로 부르는 settle 이 확정한다. 값은 서버 traces.activity 에 싣는 walk / bicycle / vehicle / unknown.
class ActivityClassifier {
  static const _hold = Duration(seconds: 20);

  /// 정지 판정이 이만큼 이어지면 확정 활동을 미상으로 되돌린다. 신호 대기에서는 미상으로 떨어지지 않아야 한다.
  static const _stillHold = Duration(minutes: 2);

  /// vehicle 이 정지 감쇠로 미상이 된 뒤 resolveRidingActivity 가 vehicle 을 이어 주는 시간.
  static const _ridingGrace = Duration(minutes: 2);

  /// 탈것 속도로 움직인 뒤 이만큼은 vehicle 로 본다. 역에 섰다 떠난 열차가 다시 탈것 속도로 판정될 때까지다.
  static const _motionHold = Duration(minutes: 2);

  String _confirmed = 'unknown';
  String? _candidate;
  DateTime? _since;
  DateTime? _stillSince;

  /// _confirmed 가 vehicle 에서 정지 감쇠로 미상이 된 시각. 다른 활동이 확정되면 지운다.
  DateTime? _vehicleDecayedAt;

  /// 마지막으로 탈것 속도로 움직인 시각. 그 뒤에 시작된 활동이 확정되거나 _motionHold 가 지나면 지운다.
  DateTime? _motionAt;

  /// 현재 활동. 탈것 속도로 움직이고 있으면 폰 활동 인식보다 앞서 vehicle 이다.
  String get current => _motionAt == null ? _confirmed : 'vehicle';

  /// 구간 넘김 보류(LegTracker.isRiding)에 넘길 활동. 폰 활동 인식의 확정 활동이고, vehicle 에서 정지 감쇠로 미상이 된 뒤
  /// _ridingGrace 안이면 vehicle 이다. 탈것 속도(_motionAt)는 넣지 않는다 — 내린 뒤에도 _motionHold 동안 남아 다음 구간을 막는다.
  String resolveRidingActivity(DateTime now) {
    final at = _vehicleDecayedAt;
    if (_confirmed == 'unknown' &&
        at != null &&
        now.difference(at) < _ridingGrace) {
      return 'vehicle';
    }
    return _confirmed;
  }

  /// 위치가 탈것 속도로 움직였다(VehicleMotionDetector).
  void observeVehicleMotion(DateTime now) => _motionAt = now;

  /// 활동 인식 type(WALKING/RUNNING/ON_BICYCLE/IN_VEHICLE/STILL/UNKNOWN)·confidence(HIGH/MEDIUM/LOW) 를 넣는다.
  /// LOW 신뢰도·UNKNOWN 은 후보가 되지 않고 후보도 지우지 않는다. STILL 은 후보는 두고 정지 시작 시각만 잰다.
  void observe(String type, String confidence, DateTime now) {
    if (confidence == 'LOW') return;
    final mapped = _mapType(type);
    if (mapped == 'still') {
      _stillSince ??= now; // 정지가 이어진 시작 시각. 이미 재고 있으면 그대로 둔다
      return;
    }
    if (mapped == 'unknown') return;
    _stillSince = null; // 움직임 판정이 왔으면 정지가 끊겼다
    if (mapped == _confirmed && _motionAt == null) {
      _candidate = null;
      _since = null;
      return;
    }
    if (mapped != _candidate) {
      _candidate = mapped;
      _since = now;
    }
  }

  /// 위치 샘플마다, 그리고 위치가 끊긴 지하를 위해 10초 주기 점검에서도 부른다. 후보가 _hold 이상 유지됐으면
  /// 확정하고, 그런 후보가 없는데 정지가 _stillHold 이상 이어졌으면 미상으로 되돌린다. 확정 활동이 바뀌었으면 true.
  bool settle(DateTime now) {
    final motionAt = _motionAt;
    if (motionAt != null && now.difference(motionAt) >= _motionHold) {
      _motionAt = null;
    }
    final candidate = _candidate, since = _since;
    if (candidate != null && since != null && now.difference(since) >= _hold) {
      _confirmed = candidate;
      if (motionAt != null && since.isAfter(motionAt)) _motionAt = null;
      _vehicleDecayedAt = null;
      _candidate = null;
      _since = null;
      // 정지 시계는 건드리지 않는다. 움직임 관측이 이미 지운다.
      return true;
    }
    final still = _stillSince;
    if (still == null ||
        _confirmed == 'unknown' ||
        now.difference(still) < _stillHold) {
      return false;
    }
    if (_confirmed == 'vehicle') _vehicleDecayedAt = now;
    _confirmed = 'unknown';
    return true;
  }

  static String _mapType(String type) {
    switch (type) {
      case 'WALKING':
      case 'RUNNING':
        return 'walk';
      case 'ON_BICYCLE':
        return 'bicycle';
      case 'IN_VEHICLE':
        return 'vehicle';
      case 'STILL':
        return 'still';
      default:
        return 'unknown';
    }
  }

  /// 안내 구간 수단(walk/bicycle/transit)과 판정이 어긋나는가. 미상은 어긋남이 아니고, 대중교통 구간의 걷기(역 구내
  /// 이동)도 정상이다.
  static bool isMismatch(String legMode, String activity) {
    switch (activity) {
      case 'walk':
        return legMode == 'bicycle';
      case 'bicycle':
        return legMode != 'bicycle';
      case 'vehicle':
        return legMode != 'transit';
      default:
        return false;
    }
  }

  static String describeActivity(String activity) {
    switch (activity) {
      case 'walk':
        return '걷기';
      case 'bicycle':
        return '자전거';
      case 'vehicle':
        return '차량';
      default:
        return '미상';
    }
  }
}
