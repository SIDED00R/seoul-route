/// 도보·자전거 구간의 안내 단계 하나(서버 leg.steps[]). direction 은 이 단계 시작점에서의 회전(OTP relativeDirection),
/// distanceMeters 는 그 뒤로 가는 거리. street 는 이름 있는 길에만 있고, entrance 는 역 출입구를 지나는 단계에만 있다.
class WalkStep {
  const WalkStep({
    required this.direction,
    this.street = '',
    required this.distanceMeters,
    required this.lat,
    required this.lon,
    this.exit = '',
    this.entrance = '',
  });

  factory WalkStep.fromJson(Map<String, dynamic> j) => WalkStep(
    direction: j['direction'] as String? ?? '',
    street: j['street'] as String? ?? '',
    distanceMeters: (j['distance_meters'] as num?)?.toDouble() ?? 0,
    lat: (j['latitude'] as num?)?.toDouble() ?? 0,
    lon: (j['longitude'] as num?)?.toDouble() ?? 0,
    exit: j['exit'] as String? ?? '',
    entrance: j['entrance'] as String? ?? '',
  );

  final String direction;
  final String street;
  final double distanceMeters;
  final double lat;
  final double lon;
  final String exit;
  final String entrance;
}

/// 대중교통 구간의 중간 정차 하나(서버 leg.stops[]). offsetSeconds 는 구간 출발부터 이 정차 도착까지의 초다.
class TransitStop {
  const TransitStop({
    required this.name,
    required this.lat,
    required this.lon,
    this.offsetSeconds = 0,
  });

  factory TransitStop.fromJson(Map<String, dynamic> j) => TransitStop(
    name: j['name'] as String? ?? '',
    lat: (j['latitude'] as num?)?.toDouble() ?? 0,
    lon: (j['longitude'] as num?)?.toDouble() ?? 0,
    offsetSeconds: (j['offset_seconds'] as num?)?.toInt() ?? 0,
  );

  final String name;
  final double lat;
  final double lon;
  final int offsetSeconds;
}
