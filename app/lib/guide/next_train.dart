import 'package:flutter/foundation.dart';

import '../api_client.dart';
import '../route/itinerary.dart';

/// 승강장에 들어올 열차 하나(서버 GET /subway/arrivals 의 arrivals[]).
class NextTrain {
  const NextTrain({
    required this.arrivesAt,
    this.destination = '',
    this.express = false,
  });

  /// receivedAt 은 응답을 받은 시각이다. 서버는 그때부터 도착까지 남은 초를 준다.
  factory NextTrain.fromJson(Map<String, dynamic> json, DateTime receivedAt) =>
      NextTrain(
        arrivesAt: receivedAt.add(
          Duration(seconds: (json['seconds'] as num).toInt()),
        ),
        destination: (json['destination'] as String?) ?? '',
        express: (json['express'] as bool?) ?? false,
      );

  final DateTime arrivesAt;
  final String destination;
  final bool express;

  /// "3분 뒤 인천행 급행". 1분이 안 남았으면 "곧 도착".
  String describe(DateTime now) {
    final minutes = arrivesAt.difference(now).inSeconds ~/ 60;
    return [
      minutes < 1 ? '곧 도착' : '$minutes분 뒤',
      if (destination.isNotEmpty) '$destination행',
      if (express) '급행',
    ].join(' ');
  }
}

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
    final now = _readClock();
    final live = _describeComing(_trains, now);
    if (live.isNotEmpty) return '다음 열차 $live';
    // 가장 빠른 열차부터 세우려고 시각으로 줄 세운다. 앞차 목록은 늦은 것부터 온다.
    final departures = [
      for (final text in [
        ...leg.previousDepartures,
        leg.start,
        ...leg.nextDepartures,
      ])
        ?DateTime.tryParse(text),
    ]..sort();
    final planned = _describeComing([
      for (final time in departures) NextTrain(arrivesAt: time),
    ], now);
    return planned.isEmpty ? '' : '다음 열차 $planned (시간표)';
  }

  static String _describeComing(List<NextTrain> trains, DateTime now) => trains
      .where((train) => train.arrivesAt.add(_dwell).isAfter(now))
      .take(_shownCount)
      .map((train) => train.describe(now))
      .join(', ');
}
