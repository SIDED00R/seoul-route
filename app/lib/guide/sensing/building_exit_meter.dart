import 'dart:math';

/// 안내를 켠 뒤의 기압으로 건물을 나오는 데 걸린 시간을 잰다. 지상의 기압은 밖에서 걷는 것이 확인돼야 알 수 있어, 그때까지
/// 모아 둔 기압에서 지상 높이에 처음 닿은 때를 거슬러 찾는다.
class BuildingExitMeter {
  /// plannedStart 는 여정의 출발 시각이다. 모르면 null.
  BuildingExitMeter({this._plannedStart});

  /// 출발 시각 전에 내려오면 처음과 끝의 약 2m 씩은 재지 못한다. 잰 시간이 이보다 짧으면 낮은 층이라 거의 재지 못한 것으로 보고 버린다.
  static const _shortestExit = Duration(seconds: 10);

  /// 나오는 데 이보다 오래 걸렸으면 건물 안에서 다른 일을 본 것으로 보고 버린다.
  static const _longestExit = Duration(minutes: 15);

  /// 안내를 켜고 이만큼 지나도 지상이 확인되지 않으면 그만 모은다. 그동안 날씨로도 기압이 변해 처음 값과 견줄 수 없다.
  static const _longestWatch = Duration(hours: 1);

  /// 기압 차이가 이만큼(약 2m) 안이면 같은 높이로 본다. 지면 근처에서 8m 에 약 1hPa 다. 실제 기록이 모이면 _oneFloorHpa 와 함께
  /// 다시 맞춘다.
  static const _sameLevelHpa = 0.25;

  /// 지상보다 이만큼(약 3m, 한 층) 넘게 높은 곳에서 켰을 때만 내려온 것으로 본다.
  static const _oneFloorHpa = 0.375;

  /// 기압은 앞뒤 이만큼의 표본과 함께 본 가운데 값으로 읽는다. 문이 닫히거나 폰이 눌리면 잠깐 튄다.
  static const _neighborCount = 2;

  final DateTime? _plannedStart;
  final List<(DateTime, double)> _samples = [];

  Duration get _watched => _samples.last.$1.difference(_samples.first.$1);

  /// 기압 센서 값(hPa)을 넣는다. 처음 넣은 때를 안내를 켠 때로 본다.
  void observePressure(double pressureHpa, DateTime at) {
    if (_samples.isNotEmpty && _watched > _longestWatch) return;
    _samples.add((at, pressureHpa));
  }

  /// 지금 지상에 있을 때, 나서기 시작한 때부터 지상 높이에 처음 닿은 때까지의 초. 재지 못했거나 지상보다 한 층 넘게 높은 곳에서 켜지
  /// 않았으면 null 이다(안내를 밖에서 켰을 수도 있어 0 으로 치지 않는다).
  int? measureSeconds() {
    if (_samples.isEmpty || _watched > _longestWatch) return null;
    final groundHpa = _readSmoothed(_samples.length - 1);
    if (groundHpa - _readSmoothed(0) <= _oneFloorHpa) return null;
    var reached = 0;
    while (_readSmoothed(reached) < groundHpa - _sameLevelHpa) {
      reached++;
    }
    final exit = _samples[reached].$1.difference(_findSetOffAt(reached));
    if (exit < _shortestExit || exit > _longestExit) return null;
    return exit.inSeconds;
  }

  /// 나서기 시작한 때. 여정의 출발 시각이 지난 뒤 안내를 켰으면 켠 때다. 남았으면 위층에서 기다린 시간이 들어가지 않게 출발 시각과
  /// 내려오기 시작한 때 가운데 이른 쪽으로 본다. reached 는 지상 높이에 닿은 표본이다.
  DateTime _findSetOffAt(int reached) {
    final startedAt = _samples.first.$1, plannedStart = _plannedStart;
    if (plannedStart == null || !plannedStart.isAfter(startedAt)) {
      return startedAt;
    }
    final startHpa = _readSmoothed(0);
    var last = reached - 1;
    while ((_readSmoothed(last) - startHpa).abs() > _sameLevelHpa) {
      last--;
    }
    final descendedAt = _samples[last].$1;
    return plannedStart.isBefore(descendedAt) ? plannedStart : descendedAt;
  }

  double _readSmoothed(int i) {
    final around = _samples.sublist(
      max(0, i - _neighborCount),
      min(_samples.length, i + _neighborCount + 1),
    );
    final sorted = [for (final sample in around) sample.$2]..sort();
    return sorted[sorted.length ~/ 2];
  }
}
