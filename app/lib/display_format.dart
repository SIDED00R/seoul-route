/// "HH:MM". 안내 화면·알림창·홈의 안내 카드가 같은 형식을 쓴다.
String formatClock(DateTime time) =>
    '${time.hour.toString().padLeft(2, '0')}:${time.minute.toString().padLeft(2, '0')}';

/// 거리 표기. 1km 미만은 m, 이상은 소수 한 자리 km("850m", "1.2km").
String formatDistance(num meters) => meters.round() < 1000
    ? '${meters.round()}m'
    : '${(meters / 1000).toStringAsFixed(1)}km';

/// 경유지 체류 표기. "바로 통과" / "5분" / "1시간 30분".
String formatStay(int minutes) {
  if (minutes <= 0) return '바로 통과';
  final hours = minutes ~/ 60, restMinutes = minutes % 60;
  if (hours == 0) return '$restMinutes분';
  return restMinutes == 0 ? '$hours시간' : '$hours시간 $restMinutes분';
}
