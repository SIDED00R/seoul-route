/// 타는 역이나 정류장에 올 열차나 버스 하나(서버 GET /subway/arrivals, /bus/arrivals 의 arrivals[]). 버스는 시각만 온다.
class NextArrival {
  const NextArrival({
    required this.arrivesAt,
    this.destination = '',
    this.express = false,
    this.platform = '',
  });

  /// receivedAt 은 응답을 받은 시각이다. 서버는 그때부터 도착까지 남은 초를 준다.
  factory NextArrival.fromJson(
    Map<String, dynamic> json,
    DateTime receivedAt,
  ) => NextArrival(
    arrivesAt: receivedAt.add(
      Duration(seconds: (json['seconds'] as num).toInt()),
    ),
    destination: (json['destination'] as String?) ?? '',
    express: (json['express'] as bool?) ?? false,
    platform: (json['platform'] as String?) ?? '',
  );

  final DateTime arrivesAt;
  final String destination;
  final bool express;

  /// 이 열차가 서는 승강장 번호. 모르면 빈 문자열.
  final String platform;

  /// "3분 뒤 인천행 급행". 1분이 안 남았으면 "곧 도착". 구간의 승강장 legPlatform 과 다른 데 서면 "2번 승강장" 을 붙인다.
  String describe(DateTime now, {required String legPlatform}) {
    final minutes = arrivesAt.difference(now).inSeconds ~/ 60;
    return [
      minutes < 1 ? '곧 도착' : '$minutes분 뒤',
      if (destination.isNotEmpty) '$destination행',
      if (express) '급행',
      if (platform.isNotEmpty && platform != legPlatform) '$platform번 승강장',
    ].join(' ');
  }
}
