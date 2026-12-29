import 'package:flutter/foundation.dart';

import '../../api_client.dart';
import '../../itinerary/itinerary.dart';
import 'next_train.dart';

/// 곧 탈 지하철·철도 구간의 다음 열차를 주기적으로 물어 둔다. 실시간 값이 없으면 경로 응답의 시간표로 보여 준다.
class NextTrainBoard {
  NextTrainBoard(this._api, this._readClock);

  static const _refreshGap = Duration(seconds: 30);

  /// 도착 시각이 이만큼 지난 열차는 떠난 것으로 본다.
  static const _dwell = Duration(seconds: 30);
  static const _shownCount = 2;

  final ApiClient _api;
  final DateTime Function() _readClock;
  Leg? _leg;
  DateTime? _triedAt;
  List<NextTrain> _trains = const [];

  /// leg 의 다음 열차를 묻는다. 앞서 물은 지 _refreshGap 이 안 됐으면 묻지 않는다. leg 가 null 이면 있던 것을 지운다. 새로
  /// 받았으면 true.
  Future<bool> refresh(Leg? leg) async {
    if (!identical(leg, _leg)) {
      _leg = leg;
      _triedAt = null;
      _trains = const [];
    }
    final now = _readClock(), triedAt = _triedAt;
    if (leg == null ||
        leg.nextStop.isEmpty ||
        (triedAt != null && now.difference(triedAt) < _refreshGap)) {
      return false;
    }
    _triedAt = now;
    try {
      final trains = await _api.fetchNextTrains(leg, _readClock);
      if (!identical(leg, _leg)) return false;
      _trains = trains;
      return true;
    } catch (e) {
      // 안내에 덧붙는 정보라 못 받으면 앞서 받은 열차나 시간표를 보여 준다.
      if (kDebugMode) debugPrint('next trains failed: $e');
      return false;
    }
  }

  /// "다음 열차 3분 뒤 인천행, 8분 뒤 동인천행 급행". 실시간 값이 없어 시간표로 채웠으면 끝에 "(시간표)" 를 붙인다. 보여 줄 열차가
  /// 없으면 빈 문자열.
  String describe() {
    final leg = _leg;
    if (leg == null) return '';
    final live = _describeComing(_trains, leg);
    if (live.isNotEmpty) return '다음 열차 $live';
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
      for (final time in departures) NextTrain(arrivesAt: time),
    ], leg);
    return planned.isEmpty ? '' : '다음 열차 $planned (시간표)';
  }

  String _describeComing(List<NextTrain> trains, Leg leg) {
    final now = _readClock();
    return trains
        .where((train) => train.arrivesAt.add(_dwell).isAfter(now))
        .take(_shownCount)
        .map((train) => train.describe(now, legPlatform: leg.platform))
        .join(', ');
  }
}
