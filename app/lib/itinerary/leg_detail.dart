import '../display_format.dart';

/// 도보·자전거 구간의 안내 단계 하나(서버 leg.steps[]). direction 은 이 단계 시작점에서의 회전(OTP relativeDirection),
/// distanceMeters 는 그 뒤로 가는 거리. street 는 이름 있는 길에만 있고, entrance 는 역 출입구를 지나는 단계에만 있다.
class WalkStep {
  const WalkStep({
    required this.direction,
    this.street = '',
    required this.distanceMeters,
    required this.latitude,
    required this.longitude,
    this.exit = '',
    this.entrance = '',
    this.crosswalk = false,
  });

  factory WalkStep.fromJson(Map<String, dynamic> json) => WalkStep(
    direction: json['direction'] as String? ?? '',
    street: json['street'] as String? ?? '',
    distanceMeters: (json['distance_meters'] as num?)?.toDouble() ?? 0,
    latitude: (json['latitude'] as num?)?.toDouble() ?? 0,
    longitude: (json['longitude'] as num?)?.toDouble() ?? 0,
    exit: json['exit'] as String? ?? '',
    entrance: json['entrance'] as String? ?? '',
    crosswalk: json['crosswalk'] as bool? ?? false,
  );

  final String direction;
  final String street;
  final double distanceMeters;
  final double latitude;
  final double longitude;
  final String exit;
  final String entrance;
  final bool crosswalk; // 이 단계 시작점에서 횡단보도를 건넌다(direction 은 CONTINUE)

  /// 할 일 없이 앞 단계에서 곧장 이어지는 단계.
  bool get isPlainStraight => direction == 'CONTINUE' && !crosswalk;
}

/// 대중교통 구간의 중간 정차 하나(서버 leg.stops[]). offsetSeconds 는 구간 출발부터 이 정차 도착까지의 초다.
class TransitStop {
  const TransitStop({
    required this.name,
    required this.latitude,
    required this.longitude,
    this.offsetSeconds = 0,
  });

  factory TransitStop.fromJson(Map<String, dynamic> json) => TransitStop(
    name: json['name'] as String? ?? '',
    latitude: (json['latitude'] as num?)?.toDouble() ?? 0,
    longitude: (json['longitude'] as num?)?.toDouble() ?? 0,
    offsetSeconds: (json['offset_seconds'] as num?)?.toInt() ?? 0,
  );

  final String name;
  final double latitude;
  final double longitude;
  final int offsetSeconds;
}

/// 지하철 구간을 타는 동안 볼 공지 하나(서버 leg.notices[]): 지연, 무정차 통과 등.
class SubwayNotice {
  const SubwayNotice({required this.title, required this.postedAt});

  factory SubwayNotice.fromJson(Map<String, dynamic> json) => SubwayNotice(
    title: json['title'] as String,
    postedAt: DateTime.parse(json['at'] as String).toLocal(),
  );

  final String title;
  final DateTime postedAt;

  /// "4호선 혜화역 무정차 통과 (1월 4일 08:43 공지)". 끝났다는 공지가 늦을 수 있어 언제 올린 것인지 함께 적는다.
  String get label =>
      '$title (${postedAt.month}월 ${postedAt.day}일 ${formatClock(postedAt)} 공지)';
}

/// 지하철 하차역의 설비 하나(서버 leg.fast_exit[]): 계단·에스컬레이터·엘리베이터와 그 앞 칸-문("3-3") 목록.
class FastExitFacility {
  const FastExitFacility({required this.name, required this.doors});

  factory FastExitFacility.fromJson(Map<String, dynamic> json) =>
      FastExitFacility(
        name: json['facility'] as String? ?? '',
        doors: ((json['doors'] as List<dynamic>?) ?? const [])
            .map((door) => door as String)
            .toList(),
      );

  final String name;
  final List<String> doors;
}
