// 백엔드 /routes/plan 응답 모델. 필드명은 backend/internal/otp 의 Itinerary·Leg JSON 태그와 같다.

import '../display_format.dart';
import 'leg_detail.dart';
import 'route_label.dart';

/// 서버 RFC3339 시각("2026-09-14T14:05:00+09:00")의 "14:05". 서버가 서울 시각으로 내려 주므로 기기 시간대와 무관하다.
String _extractClock(String timestamp) =>
    timestamp.length >= 16 ? timestamp.substring(11, 16) : timestamp;

List<String> _readStrings(Map<String, dynamic> json, String key) =>
    ((json[key] as List<dynamic>?) ?? const []).cast<String>();

List<int> _readIntegers(Map<String, dynamic> json, String key) =>
    ((json[key] as List<dynamic>?) ?? const [])
        .map((value) => (value as num).toInt())
        .toList();

List<T> _readObjects<T>(
  Map<String, dynamic> json,
  String key,
  T Function(Map<String, dynamic>) parse,
) => ((json[key] as List<dynamic>?) ?? const [])
    .map((item) => parse(item as Map<String, dynamic>))
    .toList();

/// 따릉이 대여소의 남은 대수. 서버가 대수를 모르면(has_bike_count 가 아니면) null 이라 0대와 구분한다.
int? _readBikesAvailable(Map<String, dynamic> json) =>
    (json['has_bike_count'] as bool?) ?? false
    ? (json['bikes_available'] as num?)?.toInt() ?? 0
    : null;

class Leg {
  const Leg({
    required this.mode,
    required this.durationSeconds,
    required this.distanceMeters,
    required this.fromName,
    required this.toName,
    required this.fromLatitude,
    required this.fromLongitude,
    required this.toLatitude,
    required this.toLongitude,
    required this.route,
    this.routeId = '',
    this.fromStopId = '',
    required this.rentedBike,
    required this.transitLeg,
    required this.polyline,
    required this.start,
    required this.end,
    this.previousDepartures = const [],
    this.nextDepartures = const [],
    this.headwaySeconds = 0,
    this.realtimeArrivalsSeconds = const [],
    this.crossingCount = 0,
    this.crossingWaitSeconds = 0,
    this.inStation = false,
    this.color = '',
    this.textColor = '',
    this.bikesAvailable,
    this.fastExit = const [],
    this.headsign = '',
    this.steps = const [],
    this.stops = const [],
    this.nextStop = '',
    this.platform = '',
    this.laterStops = const [],
    this.notices = const [],
    this.stayVia = 0,
    this.staySeconds = 0,
    this.raw = const {},
  });

  final String mode; // WALK / BICYCLE / BUS / SUBWAY ...
  final double durationSeconds;
  final double distanceMeters;
  final String fromName;
  final String toName;
  final double fromLatitude;
  final double fromLongitude;
  final double toLatitude;
  final double toLongitude;
  final String route; // 버스 번호·호선
  final String routeId; // 노선과 타는 정류장의 ID. 버스의 다음 차를 물을 때 쓴다
  final String fromStopId;
  final bool rentedBike; // 따릉이 leg
  final bool transitLeg;
  final String polyline; // Google encoded polyline
  final String start; // RFC3339
  final String end;
  final List<String> previousDepartures; // 같은 구간 이전 차 출발(RFC3339, 지하철)
  final List<String> nextDepartures; // 다음 차 출발(RFC3339, 지하철)
  final int headwaySeconds; // 배차간격(버스, 생성 GTFS)
  final List<int> realtimeArrivalsSeconds; // 첫 탑승 정류장의 실시간 다음 차(초)
  final int crossingCount; // 도보·따릉이 leg 가 건너는 횡단보도 수
  final double
  crossingWaitSeconds; // 그중 신호가 있는 곳의 기대 대기(초). durationSeconds 에 이미 포함
  final bool inStation; // 역 출입구를 지나지 않는 역 안 환승 통로 도보(지하라 위치가 잡히지 않는다)
  final String
  color; // 노선 색(GTFS route_color, # 없는 6자리 16진수). 없으면 수단별 기본 팔레트를 쓴다
  final String textColor; // 그 색 위에 얹을 글자색
  final int? bikesAvailable; // 따릉이 대여 구간에서 빌릴 대여소의 남은 대수. 모르면 null(0대와 구분한다)
  final List<FastExitFacility> fastExit; // 지하철 하차역의 설비·환승 통로 앞 칸-문(자료가 있는 역만)
  final String headsign; // 탑승 차량의 행선지(대중교통)
  final List<WalkStep> steps; // 도보·자전거 안내 단계
  final List<TransitStop> stops; // 중간 정차(탑승·하차 제외)
  final String nextStop; // 탑승 후 첫 정차역 이름
  final String platform; // 지하철·철도를 타는 승강장 번호. 모르면 빈 문자열
  final List<TransitStop> laterStops; // 하차역 뒤에 그 열차가 서는 역(지하철·철도, 가까운 순)
  final List<SubwayNotice> notices; // 이 구간을 타는 동안 볼 지하철 공지(새 것부터)
  final int stayVia; // 이 leg 끝이 체류하는 경유지면 그 번호(1부터), 아니면 0
  final double staySeconds; // 그 경유지 체류(초)

  /// 이 leg 를 만든 서버 응답 그대로. 진행 중인 안내를 디스크에 남겼다가 되살릴 때 쓴다(guide/guide_store.dart).
  /// 코드로 만든 leg(테스트)는 비어 있다.
  final Map<String, dynamic> raw;

  factory Leg.fromJson(Map<String, dynamic> json) => Leg(
    raw: json,
    mode: json['mode'] as String,
    durationSeconds: (json['duration_seconds'] as num).toDouble(),
    distanceMeters: (json['distance_meters'] as num).toDouble(),
    fromName: (json['from_name'] as String?) ?? '',
    toName: (json['to_name'] as String?) ?? '',
    fromLatitude: (json['from_latitude'] as num).toDouble(),
    fromLongitude: (json['from_longitude'] as num).toDouble(),
    toLatitude: (json['to_latitude'] as num).toDouble(),
    toLongitude: (json['to_longitude'] as num).toDouble(),
    route: (json['route'] as String?) ?? '',
    routeId: (json['route_id'] as String?) ?? '',
    fromStopId: (json['from_stop_id'] as String?) ?? '',
    rentedBike: (json['rented_bike'] as bool?) ?? false,
    transitLeg: (json['transit_leg'] as bool?) ?? false,
    polyline: (json['polyline'] as String?) ?? '',
    start: (json['start'] as String?) ?? '',
    end: (json['end'] as String?) ?? '',
    previousDepartures: _readStrings(json, 'previous_departures'),
    nextDepartures: _readStrings(json, 'next_departures'),
    headwaySeconds: (json['headway_seconds'] as num?)?.toInt() ?? 0,
    realtimeArrivalsSeconds: _readIntegers(json, 'realtime_arrivals_seconds'),
    crossingCount: (json['crossings'] as num?)?.toInt() ?? 0,
    crossingWaitSeconds:
        (json['crossing_wait_seconds'] as num?)?.toDouble() ?? 0,
    inStation: (json['in_station'] as bool?) ?? false,
    color: (json['color'] as String?) ?? '',
    textColor: (json['text_color'] as String?) ?? '',
    bikesAvailable: _readBikesAvailable(json),
    fastExit: _readObjects(json, 'fast_exit', FastExitFacility.fromJson),
    headsign: (json['headsign'] as String?) ?? '',
    steps: _readObjects(json, 'steps', WalkStep.fromJson),
    stops: _readObjects(json, 'stops', TransitStop.fromJson),
    nextStop: (json['next_stop'] as String?) ?? '',
    platform: (json['platform'] as String?) ?? '',
    laterStops: _readObjects(json, 'later_stops', TransitStop.fromJson),
    notices: _readObjects(json, 'notices', SubwayNotice.fromJson),
    stayVia: (json['stay_via'] as num?)?.toInt() ?? 0,
    staySeconds: (json['stay_seconds'] as num?)?.toDouble() ?? 0,
  );

  /// "횡단보도 3곳, 신호 대기 약 2분". 신호가 있는 곳이 없으면 앞부분만, 횡단보도가 없으면 null.
  String? get crossingLabel {
    if (crossingCount == 0) return null;
    if (crossingWaitSeconds == 0) return '횡단보도 $crossingCount곳';
    return '횡단보도 $crossingCount곳, 신호 대기 약 ${(crossingWaitSeconds / 60).round()}분';
  }

  /// 내 발로 움직이는 구간(도보·자전거). 거리는 이때만 보여 준다.
  bool get selfPowered => mode == 'WALK' || mode == 'BICYCLE';

  /// 지하철·철도 탑승 구간.
  bool get ridesRail => transitLeg && (mode == 'SUBWAY' || mode == 'RAIL');

  /// 타는 곳의 다음 차를 서버에 물을 수 있는 구간인지.
  bool get hasLiveArrivals => ridesRail
      ? nextStop.isNotEmpty
      : transitLeg && routeId.isNotEmpty && fromStopId.isNotEmpty;

  /// "검색 당시 자전거 3대". 실시간 대수를 모르면 null.
  /// 경로를 찾은 순간의 값이고 그 뒤로 갱신되지 않는다 — 서버는 10분 넘게 낡은 스냅샷이면 아예 안 내려주지만,
  /// 응답이 앱에 온 뒤 흐르는 시간에는 상한이 없다.
  String? get bikesLabel =>
      bikesAvailable == null ? null : '검색 당시 자전거 $bikesAvailable대';

  /// "1번 승강장". 타는 승강장 번호를 모르면 빈 문자열.
  String get platformLabel => platform.isEmpty ? '' : '$platform번 승강장';

  /// "내릴 때 에스컬레이터 3-3, 8-1 / 계단 2-1". 하차역 설비 앞 칸-문. 자료가 없으면 null.
  String? get fastExitLabel => fastExit.isEmpty
      ? null
      : '내릴 때 ${fastExit.map((facility) => '${facility.name} ${facility.doors.join(', ')}').join(' / ')}';

  /// 앞뒤 차 안내 한 줄. 시간표 앞뒤 차 > 배차간격 순으로 있는 것만 보여준다. 없으면 null.
  String? get scheduleLabel {
    final parts = <String>[];
    if (previousDepartures.isNotEmpty) {
      parts.add('앞차 ${previousDepartures.map(_extractClock).join(', ')}');
    }
    if (nextDepartures.isNotEmpty) {
      parts.add('다음 ${nextDepartures.map(_extractClock).join(', ')}');
    }
    if (headwaySeconds > 0) parts.add('배차 약 ${(headwaySeconds / 60).round()}분');
    return parts.isEmpty ? null : parts.join('\n');
  }

  /// 대중교통 구간의 "성수 방면, 5정거장"(정거장 수는 하차역 포함). 행선지가 없으면 정거장 수만, 대중교통이 아니면 null.
  String? get rideLabel {
    if (!transitLeg) return null;
    final count = stops.length + 1;
    return headsign.isEmpty ? '$count정거장' : '$headsign 방면, $count정거장';
  }

  /// "16분". 반올림한 소요 시간.
  String get minutesLabel => '${(durationSeconds / 60).round()}분';

  /// 노선 색 칸에 넣을 짧은 이름("402", "2호선"). 노선이 없으면 수단 이름이다.
  String get shortLabel => route.isEmpty ? label : route;

  /// "14:05" 출발·"14:17" 도착. 시각이 없으면 빈 값.
  String get startClock => start.isEmpty ? '' : _extractClock(start);
  String get endClock => end.isEmpty ? '' : _extractClock(end);

  /// 화면에 보여줄 수단 이름. 따릉이는 BICYCLE 에 rentedBike 가 붙는다.
  String get label {
    switch (mode) {
      case 'WALK':
        return '도보';
      case 'BICYCLE':
        return rentedBike ? '따릉이' : '자전거';
      case 'BUS':
        return route.isEmpty ? '버스' : '버스 $route';
      case 'SUBWAY':
      case 'RAIL':
        return route.isEmpty ? '지하철' : route;
      default:
        return mode;
    }
  }
}

class Itinerary {
  const Itinerary({
    required this.start,
    required this.end,
    required this.durationSeconds,
    required this.transferCount,
    required this.walkDistanceMeters,
    required this.legs,
    this.realtime = false,
    this.realtimeDeltaSeconds = 0,
    this.departInSeconds = 0,
    this.crossingWaitSeconds = 0,
    this.replanned = false,
    this.labels = const [],
    this.raw = const {},
  });

  final String start;
  final String end;
  final double durationSeconds;
  final int transferCount;
  final double walkDistanceMeters;
  final List<Leg> legs;
  final bool realtime; // 첫 탑승 대기가 실시간 도착정보로 보정됨
  final double realtimeDeltaSeconds; // 실시간 보정 뒤 도착 시각 이동량(초, 음수면 시간표보다 이른 도착)
  final double
  departInSeconds; // 지금 출발 요청에서 출발까지 기다리는 초. 총 소요 = departIn + duration
  final double
  crossingWaitSeconds; // 도보·따릉이 구간 신호 횡단보도 기대 대기 합(초, durationSeconds 에 포함)
  final bool replanned; // 횡단보도 대기로 탑승을 놓쳐 그 지점부터 다시 탐색한 여정

  /// 목록에 고른 기준. 모든 구간을 도보·따릉이로 고정하거나 열차 안에서 다시 찾은 요청에서는 빈다.
  final List<RouteLabel> labels;

  /// 이 여정을 만든 서버 응답 그대로(Leg.raw 와 같은 쓰임).
  final Map<String, dynamic> raw;

  factory Itinerary.fromJson(Map<String, dynamic> json) => Itinerary(
    raw: json,
    start: (json['start'] as String?) ?? '',
    end: (json['end'] as String?) ?? '',
    durationSeconds: (json['duration_seconds'] as num).toDouble(),
    transferCount: (json['transfers'] as num?)?.toInt() ?? 0,
    walkDistanceMeters: (json['walk_distance_meters'] as num?)?.toDouble() ?? 0,
    legs: ((json['legs'] as List<dynamic>?) ?? const [])
        .map((leg) => Leg.fromJson(leg as Map<String, dynamic>))
        .toList(),
    realtime: (json['realtime'] as bool?) ?? false,
    realtimeDeltaSeconds:
        (json['realtime_delta_seconds'] as num?)?.toDouble() ?? 0,
    departInSeconds: (json['depart_in_seconds'] as num?)?.toDouble() ?? 0,
    crossingWaitSeconds:
        (json['crossing_wait_seconds'] as num?)?.toDouble() ?? 0,
    replanned: (json['replanned'] as bool?) ?? false,
    labels: RouteLabel.parseAll(_readStrings(json, 'labels')),
  );

  /// "횡단보도 대기 2분 포함" 배지 문구. 대기가 30초 미만이면 null.
  String? get crossingLabel {
    final minutes = (crossingWaitSeconds / 60).round();
    return minutes >= 1 ? '횡단보도 대기 $minutes분 포함' : null;
  }

  /// 횡단보도 대기로 원래 탑승을 놓쳐 다시 탐색한 여정이면 배지 문구, 아니면 null.
  String? get replannedLabel => replanned ? '환승 시각을 다시 맞춤' : null;

  /// "환승 1회, 걷기 113m". 걷지 않으면 앞부분만.
  String get transferWalkLabel {
    final transfer = transferCount == 0 ? '환승 없음' : '환승 $transferCount회';
    return walkDistanceMeters < 1
        ? transfer
        : '$transfer, 걷기 ${formatDistance(walkDistanceMeters)}';
  }

  /// "14:05" 출발·"14:40" 도착. 시각이 없으면 빈 값.
  String get startClock => _extractClock(start);
  String get endClock => _extractClock(end);

  /// 지금부터 도착까지(출발 대기 포함). 카카오맵의 "총 소요"와 같은 기준.
  int get minutes => ((departInSeconds + durationSeconds) / 60).round();

  /// 소요 시간에 든 경유지 체류 합(분). 출발지나 도착지와 같은 곳인 경유지의 체류는 들어 있지 않다.
  int get stayMinutes =>
      (legs.fold(0.0, (total, leg) => total + leg.staySeconds) / 60).round();

  /// "3분 후 출발" 문구. 1분 미만이면 null.
  String? get departLabel {
    final minutes = (departInSeconds / 60).round();
    return minutes >= 1 ? '$minutes분 후 출발' : null;
  }

  /// "4호선 혜화역 무정차 통과", 여럿이면 "4호선 혜화역 무정차 통과 외 1건". 타는 지하철에 공지가 없으면 null.
  String? get noticeLabel {
    final titles = {
      for (final leg in legs)
        for (final notice in leg.notices) notice.title,
    };
    if (titles.isEmpty) return null;
    return titles.length == 1
        ? titles.first
        : '${titles.first} 외 ${titles.length - 1}건';
  }

  /// "실시간 −3분" 같은 배지 문구(도착 시각 이동량). 도착이 그대로면 "실시간", 보정이 없으면 null.
  String? get realtimeLabel {
    if (!realtime) return null;
    final minutes = (realtimeDeltaSeconds / 60).round();
    if (minutes == 0) return '실시간';
    return '실시간 ${minutes > 0 ? '+' : '−'}${minutes.abs()}분';
  }
}

class PlanResult {
  const PlanResult({required this.itineraries, this.reason});

  final List<Itinerary> itineraries;
  final String? reason; // 경로 없음 사유(있으면 itineraries 는 빈 목록)

  factory PlanResult.fromJson(Map<String, dynamic> json) => PlanResult(
    itineraries: ((json['itineraries'] as List<dynamic>?) ?? const [])
        .map(
          (itinerary) => Itinerary.fromJson(itinerary as Map<String, dynamic>),
        )
        .toList(),
    reason: json['reason'] as String?,
  );
}
