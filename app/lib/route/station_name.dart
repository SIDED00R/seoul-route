/// 지하철·철도 정류장 이름을 "신도림역" 꼴로 맞춘다. 서버는 환승역에 노선을 붙인 이름("신도림(1호선)")을 준다.
String formatStation(String name) {
  final base = name.split('(').first.trim();
  return base.isEmpty || base.endsWith('역') ? base : '$base역';
}
