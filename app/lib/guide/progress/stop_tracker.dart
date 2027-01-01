import 'package:latlong2/latlong.dart';

import '../../geometry.dart';
import '../../itinerary/itinerary.dart';
import '../../itinerary/leg_detail.dart';

/// 대중교통 구간에서 "하차까지 몇 정거장 남았나"를 센다(하차역 포함이라 최소 1). 한 번 줄어든 값은 다시 늘지 않는다.
/// 쓸 만한 위치가 있으면 경로선에 투영해 지나온 정차를 빼고, 없으면(지하) 정차별 계획 시각으로 센다.
/// 계획 시각은 위치로 읽은 지연(_delay)만큼 밀어서, 계획한 차를 놓치고 늦은 차를 타도 따라온다.
class StopTracker {
  /// shift 는 계획보다 밀린 시간(LegTracker.shift) — 다음 차를 탔으면 정차 시각도 그만큼 늦다.
  StopTracker(Leg leg, List<LatLng> points, {Duration shift = Duration.zero})
    : stops = leg.stops,
      _plannedStart = DateTime.tryParse(leg.start),
      _legStart = DateTime.tryParse(leg.start)?.add(shift),
      _stopAlongMeters = [
        for (final stop in leg.stops)
          projectOnPolyline(stop.latitude, stop.longitude, points).alongMeters,
      ],
      _points = points;

  final List<TransitStop> stops;
  final DateTime? _plannedStart;

  /// 밀린 시간을 더한 출발 시각.
  DateTime? _legStart;
  final List<double> _stopAlongMeters;
  final List<LatLng> _points;

  // 경로선에서 이만큼 안쪽일 때만 위치로 진행을 센다(지하철은 지상 구간에서만 잡힌다).
  static const _onRouteMeters = 80.0;
  static const _maxAccuracyMeters = 50.0;
  // 정차를 지났다고 보는 여유(m). 정차 바로 옆에서 앞뒤로 흔들려도 한 번만 줄어든다.
  static const _passedMeters = 30.0;

  int _remainingCount = -1;

  /// 열차가 계획보다 이만큼 늦다고 본 값. 시간표 판정은 정차 시각을 이만큼 민다.
  Duration _delay = Duration.zero;

  /// 위치로 확인한 통과 정차 수(단조 증가). 시간표로 줄어든 값은 섞지 않는다.
  int _passedCount = 0;

  /// 탑승역에서 열차를 기다리는 표본을 받았다. 경로선에 대기에는 부정확한 위치라도 기다린 시간을 지연으로 잡아, 시간표로 센
  /// 정거장이 앞서가지 않게 한다.
  void observeWaiting(DateTime now) => _observeDelay(0, now);

  /// 기다리는 차가 바뀌어 밀린 시간이 달라졌다. 정차 시각만 옮기고 위치로 확인한 통과 정차는 그대로 둔다.
  void updateShift(Duration shift) {
    _legStart = _plannedStart?.add(shift);
    _delay = Duration.zero;
  }

  /// 남은 정거장 수(하차역 포함). 위치가 없으면 시간표로 센다.
  int countRemainingStops(
    double? latitude,
    double? longitude,
    double accuracyMeters,
    DateTime now,
  ) {
    final alongMeters = _measureAlongHere(latitude, longitude, accuracyMeters);
    int? count;
    if (alongMeters == null) {
      count = _countRemainingBySchedule(now);
    } else {
      count = _countAfter(alongMeters);
      final passedCount = stops.length - count + 1;
      if (passedCount > _passedCount) _passedCount = passedCount;
      _observeDelay(alongMeters, now);
    }
    count ??= stops.length + 1;
    if (_remainingCount < 0 || count < _remainingCount) _remainingCount = count;
    return _remainingCount;
  }

  /// 지금 위치를 계획 시간표 위의 한 점으로 바꿔 계획 시각과 견준다. 승강장에 서 있으면 진행이 0 이라 기다린 시간이
  /// 그대로 지연으로 잡히고, 정차 사이를 계획대로 달리는 동안에는 0 이다. 늦은 쪽으로만 고친다 — 계획보다 이른
  /// 열차는 위치 판정이 알아서 센다.
  void _observeDelay(double alongMeters, DateTime now) {
    final start = _legStart;
    if (start == null) return;
    // 위치로 이미 지난 정차보다 앞으로는 되돌리지 않는다. 바닥은 정차 단위로만 움직이므로 앞으로 튄 표본은 정거장
    // 간격만큼 튀어야 기준을 옮길 수 있다.
    final floorMeters = _passedCount > 0 && _passedCount <= stops.length
        ? _stopAlongMeters[_passedCount - 1]
        : 0.0;
    final plannedSeconds = _estimatePlannedSeconds(
      alongMeters > floorMeters ? alongMeters : floorMeters,
    );
    if (plannedSeconds == null) return;
    final late = now.difference(start.add(Duration(seconds: plannedSeconds)));
    if (late > _delay) _delay = late;
  }

  /// 경로선 진행 alongMeters 에 해당하는 계획 경과초. 정차 사이는 거리로 비례 배분한다. 마지막 정차를 지났으면 남은
  /// 계획을 알 수 없어 null(그 뒤로는 셀 정차도 없다).
  int? _estimatePlannedSeconds(double alongMeters) {
    // 중간 정차 앞뒤 _passedMeters 안에서는 재지 않는다. offsetSeconds 는 도착 시각이고 출발 시각은 받아오지 않아,
    // 계획대로 서 있는 시간이 그대로 지연으로 잡힌다. 구간 출발역은 _stopAlongMeters 에 없어 예외다 — 출발 시각을 알기
    // 때문에 승강장에서 기다린 시간은 그대로 재야 한다.
    for (final stopAlongMeters in _stopAlongMeters) {
      if ((stopAlongMeters - alongMeters).abs() <= _passedMeters) return null;
    }
    var previousAlongMeters = 0.0, previousSeconds = 0;
    for (var i = 0; i < stops.length; i++) {
      final seconds = stops[i].offsetSeconds;
      // 시각을 모르는 정차는 보간에서 건너뛴다(그 정차 30m 안은 위에서 이미 걸렀다)
      if (seconds <= 0) continue;
      final stopAlongMeters = _stopAlongMeters[i];
      if (alongMeters < stopAlongMeters) {
        final spanMeters = stopAlongMeters - previousAlongMeters;
        if (spanMeters <= 0) return previousSeconds;
        return previousSeconds +
            ((seconds - previousSeconds) *
                    (alongMeters - previousAlongMeters) /
                    spanMeters)
                .round();
      }
      previousAlongMeters = stopAlongMeters;
      previousSeconds = seconds;
    }
    return null;
  }

  /// 다음 정차 이름. 남은 정거장이 하나면(다음이 하차역) null.
  String? findNextStopName() {
    if (_remainingCount <= 1 || stops.isEmpty) return null;
    final i = stops.length - (_remainingCount - 1);
    return i >= 0 && i < stops.length ? stops[i].name : null;
  }

  /// 쓸 만한 위치면 경로선 위의 진행 거리, 아니면 null.
  double? _measureAlongHere(
    double? latitude,
    double? longitude,
    double accuracyMeters,
  ) {
    if (latitude == null ||
        longitude == null ||
        accuracyMeters > _maxAccuracyMeters ||
        _points.length < 2) {
      return null;
    }
    final here = projectOnPolyline(latitude, longitude, _points);
    return here.distanceMeters > _onRouteMeters ? null : here.alongMeters;
  }

  int _countAfter(double alongMeters) {
    var count = 1; // 하차역
    for (final stopAlongMeters in _stopAlongMeters) {
      if (stopAlongMeters > alongMeters + _passedMeters) count++;
    }
    return count;
  }

  int? _countRemainingBySchedule(DateTime now) {
    final start = _legStart;
    if (start == null) return null;
    var count = 1;
    for (final stop in stops) {
      if (stop.offsetSeconds > 0 &&
          start
              .add(Duration(seconds: stop.offsetSeconds) + _delay)
              .isAfter(now)) {
        count++;
      }
    }
    return count;
  }
}
