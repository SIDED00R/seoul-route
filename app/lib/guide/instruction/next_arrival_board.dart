import 'package:flutter/foundation.dart';

import '../../api_client.dart';
import '../../itinerary/itinerary.dart';
import 'next_arrival.dart';

/// 곧 탈 구간의 다음 열차나 버스를 주기적으로 물어 둔다. 실시간 값이 없으면 열차는 경로 응답의 시간표로, 버스는 배차 간격으로 보여
/// 준다.
class NextArrivalBoard {
  NextArrivalBoard(this._api, this._readClock);

  static const _refreshGap = Duration(seconds: 30);

  /// 도착 시각이 이만큼 지난 차는 떠난 것으로 본다.
  static const _dwell = Duration(seconds: 30);
  static const _shownCount = 2;

  final ApiClient _api;
  final DateTime Function() _readClock;
  Leg? _leg;
  DateTime? _triedAt;
  List<NextArrival> _arrivals = const [];

  /// 지금 운행하지 않는 버스다.
  bool _ended = false;

  /// 이 구간을 한 번이라도 묻고 답(실패 포함)을 받았다.
  bool _answered = false;

  /// leg 의 다음 차를 묻는다. 앞서 물은 지 _refreshGap 이 안 됐으면 묻지 않는다. leg 가 null 이면 있던 것을 지운다. 보여 줄 것이
  /// 바뀌었을 수 있으면 true.
  Future<bool> refresh(Leg? leg) async {
    if (!identical(leg, _leg)) {
      _leg = leg;
      _triedAt = null;
      _arrivals = const [];
      _ended = false;
      _answered = false;
    }
    final now = _readClock(), triedAt = _triedAt;
    if (leg == null ||
        !leg.hasLiveArrivals ||
        (triedAt != null && now.difference(triedAt) < _refreshGap)) {
      return false;
    }
    _triedAt = now;
    try {
      final reply = await _api.fetchNextArrivals(leg, _readClock);
      if (!identical(leg, _leg)) return false;
      _arrivals = reply.arrivals;
      _ended = reply.ended;
    } catch (e) {
      // 안내에 덧붙는 정보라 못 받으면 앞서 받은 차나 시간표, 배차 간격을 보여 준다.
      if (kDebugMode) debugPrint('next arrivals failed: $e');
      if (!identical(leg, _leg)) return false;
    }
    _answered = true;
    return true;
  }

  /// 실시간으로 받은 도착 시각(이른 순). 이미 떠난 차는 뺀다.
  List<DateTime> get liveTimes => [
    for (final arrival in _dropDeparted(_arrivals)) arrival.arrivesAt,
  ];

  /// "다음 열차 3분 뒤 인천행, 8분 뒤 동인천행 급행", "다음 버스 3분 뒤, 12분 뒤". 보여 줄 것이 없으면 빈 문자열.
  String describe() {
    final leg = _leg;
    if (leg == null) return '';
    if (!leg.ridesRail) return _describeBus(leg);
    final live = _describeComing(_arrivals, leg);
    return live.isEmpty ? _describeTimetable(leg) : '다음 열차 $live';
  }

  /// 실시간으로 아는 버스가 _shownCount 대보다 적으면 그 뒤를 짐작하도록 배차 간격을 붙인다.
  String _describeBus(Leg leg) {
    if (!_answered) return '';
    final live = _describeComing(_arrivals, leg);
    if (live.isEmpty && _ended) return '지금 운행하지 않는 버스';
    final headwayMinutes = (leg.headwaySeconds / 60).round();
    return [
      live.isEmpty ? '버스 도착 정보 없음' : '다음 버스 $live',
      if (liveTimes.length < _shownCount && headwayMinutes > 0)
        '배차 약 $headwayMinutes분',
    ].join(', ');
  }

  /// "다음 열차 3분 뒤, 8분 뒤 (시간표)".
  String _describeTimetable(Leg leg) {
    // 가장 빠른 열차부터 세우려고 시각으로 줄 세운다. 앞차 목록은 늦은 것부터 오고, 탈 열차가 바뀐 구간은 start 가
    // nextDepartures 에도 있다.
    final departures = {
      for (final text in [
        ...leg.previousDepartures,
        leg.start,
        ...leg.nextDepartures,
      ])
        ?DateTime.tryParse(text),
    }.toList()..sort();
    final planned = _describeComing([
      for (final time in departures) NextArrival(arrivesAt: time),
    ], leg);
    return planned.isEmpty ? '' : '다음 열차 $planned (시간표)';
  }

  String _describeComing(List<NextArrival> arrivals, Leg leg) {
    final now = _readClock();
    return _dropDeparted(arrivals)
        .take(_shownCount)
        .map((arrival) => arrival.describe(now, legPlatform: leg.platform))
        .join(', ');
  }

  Iterable<NextArrival> _dropDeparted(List<NextArrival> arrivals) {
    final now = _readClock();
    return arrivals.where(
      (arrival) => arrival.arrivesAt.add(_dwell).isAfter(now),
    );
  }
}
