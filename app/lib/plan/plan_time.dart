import '../display_format.dart';

/// 길찾기 시각 조건: 지금 출발, 이 시각에 출발, 이 시각까지 도착.
enum PlanTimeKind {
  now('지금 출발'),
  depart('출발 시각'),
  arrive('도착 시각');

  const PlanTimeKind(this.label);
  final String label;
}

class PlanTime {
  const PlanTime(this.kind, this.at);

  static const now = PlanTime(PlanTimeKind.now, null);

  final PlanTimeKind kind;
  final DateTime? at; // now 면 null

  DateTime? get depart => kind == PlanTimeKind.depart ? at : null;
  DateTime? get arrive => kind == PlanTimeKind.arrive ? at : null;

  /// 시각 버튼에 쓰는 문구: "09:05 출발", "내일 09:05 도착", "10월 5일(월) 09:05 도착". now 면 "지금 출발".
  String formatLabel(DateTime today) {
    final time = at;
    if (kind == PlanTimeKind.now || time == null) return PlanTimeKind.now.label;
    final verb = kind == PlanTimeKind.depart ? '출발' : '도착';
    return '${_formatDayPrefix(time, today)}${formatClock(time)} $verb';
  }
}

/// 오늘이면 "", 내일이면 "내일 ", 그 밖이면 "10월 5일(월) ".
String _formatDayPrefix(DateTime time, DateTime today) {
  final dayDifference = DateTime(
    time.year,
    time.month,
    time.day,
  ).difference(DateTime(today.year, today.month, today.day)).inDays;
  if (dayDifference == 0) return '';
  if (dayDifference == 1) return '내일 ';
  const week = ['월', '화', '수', '목', '금', '토', '일'];
  return '${time.month}월 ${time.day}일(${week[time.weekday - 1]}) ';
}
