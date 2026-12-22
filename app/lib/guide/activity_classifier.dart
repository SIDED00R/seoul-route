/// 폰 활동 인식(안드로이드 Activity Recognition) 판정이 hold 이상 이어질 때만 현재 활동으로 확정한다.
/// 플러그인(flutter_activity_recognition 4.0.0)은 판정이 바뀔 때만 이벤트를 준다. 그래서 observe 는 후보와 시작 시각만
/// 적고, 주기적으로 부르는 settle 이 확정한다. 값은 서버 traces.activity 에 싣는 walk / bicycle / vehicle / unknown.
class ActivityClassifier {
  ActivityClassifier({
    this.hold = const Duration(seconds: 20),
    this.stillHold = const Duration(minutes: 2),
    this.ridingGrace = const Duration(minutes: 2),
  });

  final Duration hold;

  /// 정지 판정이 이만큼 이어지면 확정 활동을 미상으로 되돌린다. 신호 대기에서는 미상으로 떨어지지 않아야 한다.
  final Duration stillHold;

  /// vehicle 이 정지 감쇠로 미상이 된 뒤 resolveRidingActivity 가 vehicle 을 이어 주는 시간.
  final Duration ridingGrace;

  String current = 'unknown';
  String? _candidate;
  DateTime? _since;
  DateTime? _stillSince;

  /// current 가 vehicle 에서 정지 감쇠로 미상이 된 시각. 다른 활동이 확정되면 지운다.
  DateTime? _vehicleDecayedAt;

  /// 구간 넘김 보류(LegTracker.isRiding)에 넘길 활동. current 가 vehicle 에서 정지 감쇠로 미상이 된 뒤 ridingGrace 안이면
  /// vehicle, 그 밖에는 current 와 같다. 걷기·자전거가 확정되면 바로 current 를 따른다.
  String resolveRidingActivity(DateTime now) {
    final at = _vehicleDecayedAt;
    if (current == 'unknown' &&
        at != null &&
        now.difference(at) < ridingGrace) {
      return 'vehicle';
    }
    return current;
  }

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
    if (mapped == current) {
      _candidate = null;
      _since = null;
      return;
    }
    if (mapped != _candidate) {
      _candidate = mapped;
      _since = now;
    }
  }

  /// 위치 샘플마다, 그리고 위치가 끊긴 지하를 위해 10초 주기 점검에서도 부른다. 후보가 hold 이상 유지됐으면
  /// 확정하고, 그런 후보가 없는데 정지가 stillHold 이상 이어졌으면 미상으로 되돌린다. 확정 활동이 바뀌었으면 true.
  bool settle(DateTime now) {
    final candidate = _candidate, since = _since;
    if (candidate != null && since != null && now.difference(since) >= hold) {
      current = candidate;
      _vehicleDecayedAt = null;
      _candidate = null;
      _since = null;
      // 정지 시계는 건드리지 않는다. 움직임 관측이 이미 지운다.
      return true;
    }
    final still = _stillSince;
    if (still == null ||
        current == 'unknown' ||
        now.difference(still) < stillHold) {
      return false;
    }
    if (current == 'vehicle') _vehicleDecayedAt = now;
    current = 'unknown';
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

  static String label(String activity) {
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
