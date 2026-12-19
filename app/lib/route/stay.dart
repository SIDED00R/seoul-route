/// 경유지 체류 표기. "바로 통과" / "5분" / "1시간 30분".
String formatStay(int minutes) {
  if (minutes <= 0) return '바로 통과';
  final hours = minutes ~/ 60, restMinutes = minutes % 60;
  if (hours == 0) return '$restMinutes분';
  return restMinutes == 0 ? '$hours시간' : '$hours시간 $restMinutes분';
}
