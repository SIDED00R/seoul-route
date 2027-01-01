import '../../display_format.dart';
import '../../plan/plan_request.dart';
import '../progress/leg_tracker.dart';
import 'instruction.dart';

/// 경유지 체류. 끝날 시각을 들고, 뒤 구간의 예상 시각을 떠날 시각에 맞춰 민다.
class ViaStay {
  ViaStay(this._tracker, this._readClock, {this._until});

  final LegTracker _tracker;
  final DateTime Function() _readClock;
  DateTime? _until;

  /// 체류가 끝나는 시각(도착 + 체류). 체류 중이 아니면 null.
  DateTime? get until => _until;

  /// 구간에 들어왔을 때 부른다. arrived 면 앞 구간을 마치고 넘어온 것이라, 그 끝이 체류하는 경유지면 체류를 시작한다.
  void enterLeg({required bool arrived}) =>
      _until = arrived ? _beginStay() : null;

  /// 방금 들어온 구간 앞이 체류하는 경유지면 체류가 끝날 시각(지금 + 체류)을 돌려주고, 뒤 구간 예상 시각을 그 시각
  /// 출발 기준으로 민다. 아니면 null.
  DateTime? _beginStay() {
    final i = _tracker.index;
    if (i == 0) return null;
    final before = _tracker.legs[i - 1];
    if (before.stayVia <= 0 || before.staySeconds <= 0) return null;
    final until = _readClock().add(
      Duration(seconds: before.staySeconds.round()),
    );
    _shiftFrom(until);
    return until;
  }

  bool isOver(DateTime at) {
    final until = _until;
    return until != null && !at.isBefore(until);
  }

  /// 체류를 끝내고 지금 떠난다.
  void end() {
    _until = null;
    _shiftFrom(_readClock());
  }

  /// 현재 구간을 time 에 출발한다고 보고 밀린 시간을 다시 잰다(계획보다 이르면 0).
  void _shiftFrom(DateTime time) {
    final start = DateTime.tryParse(_tracker.current.start);
    if (start == null) return;
    final late = time.difference(start);
    _tracker.shift = late.isNegative ? Duration.zero : late;
  }

  /// 지금 보여 줄 안내. 체류 중이 아니면 구간의 안내 legInstruction 그대로다.
  Instruction resolveInstruction(
    PlanRequest request,
    Instruction legInstruction,
  ) {
    final until = _until;
    if (until == null || _tracker.index == 0) return legInstruction;
    final before = _tracker.legs[_tracker.index - 1];
    return _buildStayInstruction(
      request: request,
      stayVia: before.stayVia,
      staySeconds: before.staySeconds,
      until: until,
      now: _readClock(),
      legIndex: _tracker.index,
      after: legInstruction,
    );
  }
}

/// 경유지 체류 중 안내 문구. after 는 체류가 끝나면 이어 할 안내(경유지 다음 구간의 안내)다.
/// 음성은 체류에 들어올 때 한 번 읽는다(cueKey 'L{legIndex}:stay').
Instruction _buildStayInstruction({
  required PlanRequest request,
  required int stayVia,
  required double staySeconds,
  required DateTime until,
  required DateTime now,
  required int legIndex,
  required Instruction after,
}) {
  final i = stayVia - 1;
  final known =
      i >= 0 && i < request.via.length && request.via[i].name.isNotEmpty;
  final name = known ? request.via[i].name : '경유지 $stayVia';
  final leftSeconds = until.difference(now).inSeconds;
  final leftMinutes = leftSeconds <= 0 ? 0 : (leftSeconds / 60).ceil();
  final at = until.toLocal();
  final spokenAt = at.minute == 0 ? '${at.hour}시' : '${at.hour}시 ${at.minute}분';
  return Instruction(
    headline: '$name에서 머무는 중',
    details: ['${formatClock(at)} 출발', '$leftMinutes분 남음'],
    next: after.now,
    utterance:
        '$name에 도착했습니다. ${formatStay((staySeconds / 60).round())} 머무른 뒤 $spokenAt에 출발합니다',
    cueKey: 'L$legIndex:stay',
  );
}

/// 체류가 끝났을 때 한 번 읽을 안내. after 의 안내 시점(cueKey)으로 읽어 같은 안내를 다시 읽지 않게 한다.
Instruction buildStayOverInstruction(Instruction after) => Instruction(
  headline: after.headline,
  nextArrivals: after.nextArrivals,
  details: after.details,
  next: after.next,
  utterance: after.utterance == null
      ? '출발할 시간입니다'
      : '출발할 시간입니다. ${after.utterance}',
  cueKey: after.cueKey,
);
