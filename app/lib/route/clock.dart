/// "HH:MM". 안내 화면·알림창·홈의 안내 카드가 같은 형식을 쓴다.
String formatClock(DateTime time) =>
    '${time.hour.toString().padLeft(2, '0')}:${time.minute.toString().padLeft(2, '0')}';
