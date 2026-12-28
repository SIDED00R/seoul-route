import '../place/place.dart';

/// 구간별 수단 고정. 값은 backend/internal/route/plan.go 의 SegmentMode 와 같고, 고르는 창에 이 순서로 놓인다.
enum SegmentMode {
  any('any', '전체'),
  transit('transit', '대중교통'),
  subway('subway', '지하철만'),
  bus('bus', '버스만'),
  bike('bike', '따릉이'),
  walk('walk', '도보');

  const SegmentMode(this.value, this.label);
  final String value;
  final String label;
}

class PlanRequest {
  const PlanRequest({
    required this.origin,
    required this.destination,
    this.via = const [],
    this.segmentModes = const [],
    this.viaStayMinutes = const [],
    this.bikeLimitMinutes = 0,
    this.depart,
    this.arrive,
    this.originOnBoard = false,
    this.originBuildingSeconds = 0,
    this.destinationBuildingSeconds = 0,
  });

  final Place origin;
  final Place destination;
  final List<Place> via; // 최대 5개(서버 검증)
  final List<SegmentMode> segmentModes; // 길이 = via 수 + 1. 비면 전 구간 any
  final List<int> viaStayMinutes; // 경유지마다 머무는 분(0 = 바로 통과). 비거나 짧으면 나머지는 0
  final int bikeLimitMinutes; // 따릉이 이용권 대여 1회 한도(분). 0 이면 보내지 않는다(서버는 제한 없음)
  final DateTime? depart; // 이 시각에 출발. depart·arrive 둘 다 없으면 지금 출발
  final DateTime? arrive; // 이 시각까지 도착(서버는 경유지·구간 수단 고정이 없을 때만 받는다)

  /// 출발지가 열차 안이다(안내가 열차로 계획과 다르게 간다고 보고 다시 찾을 때만 쓴다). 서버는 출발지 근처 역에서 열차를
  /// 타고 있는 것으로 찾는다. 다시 찾기 요청은 안내 저장본에 남지 않으므로 fromJson 은 읽지 않는다.
  final bool originOnBoard;

  /// 출발지 건물을 나오는 시간과 도착지 건물에 들어가는 시간(초, 서버는 1800까지 받는다). 0 이면 보내지 않는다. 응답 여정의 출발과
  /// 도착 시각에는 들어 있고 구간 시각에는 없다.
  final int originBuildingSeconds;
  final int destinationBuildingSeconds;

  PlanRequest copyWithBuildingSeconds({
    required int originSeconds,
    required int destinationSeconds,
  }) => PlanRequest(
    origin: origin,
    destination: destination,
    via: via,
    segmentModes: segmentModes,
    viaStayMinutes: viaStayMinutes,
    bikeLimitMinutes: bikeLimitMinutes,
    depart: depart,
    arrive: arrive,
    originOnBoard: originOnBoard,
    originBuildingSeconds: originSeconds,
    destinationBuildingSeconds: destinationSeconds,
  );

  /// i 번째 경유지 체류(분).
  int readStayMinutes(int i) =>
      i < viaStayMinutes.length ? viaStayMinutes[i] : 0;

  /// 경유지 체류 합(분).
  int get totalStayMinutes =>
      [for (var i = 0; i < via.length; i++) readStayMinutes(i)]
          .fold(0, (total, minutes) => total + minutes);

  // name 은 서버가 "…역" 이면 근처 같은 이름 역(GTFS 부모역)으로 앵커링하는 데 쓴다.
  static Map<String, dynamic> _encodePoint(Place place) => {
    'latitude': place.latitude,
    'longitude': place.longitude,
    'name': place.name,
  };

  Map<String, dynamic> toJson() => {
    'origin': {
      ..._encodePoint(origin),
      if (originOnBoard) 'on_board': true,
      if (originBuildingSeconds > 0) 'building_seconds': originBuildingSeconds,
    },
    'destination': {
      ..._encodePoint(destination),
      if (destinationBuildingSeconds > 0)
        'building_seconds': destinationBuildingSeconds,
    },
    if (via.isNotEmpty)
      'via': [
        for (var i = 0; i < via.length; i++)
          {
            ..._encodePoint(via[i]),
            if (readStayMinutes(i) > 0) 'stay_minutes': readStayMinutes(i),
          },
      ],
    if (segmentModes.any((mode) => mode != SegmentMode.any))
      'segment_modes': segmentModes.map((mode) => mode.value).toList(),
    if (bikeLimitMinutes > 0) 'bike_limit_minutes': bikeLimitMinutes,
    // 서버(Go time.Time)는 시간대가 붙은 RFC3339 만 읽으므로 UTC("…Z")로 보낸다.
    if (depart != null) 'depart': depart!.toUtc().toIso8601String(),
    if (arrive != null) 'arrive': arrive!.toUtc().toIso8601String(),
  };

  /// 서버에 최근 경로로 쌓을 조건. 건물을 나오는 시간은 층을 짐작하게 하는 값이라 뺀다.
  Map<String, dynamic> toRecentJson() =>
      copyWithBuildingSeconds(originSeconds: 0, destinationSeconds: 0).toJson();

  /// toJson 을 되돌린다(디스크에 남긴 안내와 서버에 쌓인 지난 검색을 읽을 때). _encodePoint 가 이름·좌표만 싣기 때문에
  /// 주소는 빈 값이 된다 — 안내 문구는 이름만 쓴다. segment_modes 가 없거나 null 이면 전 구간 any 로 본다.
  factory PlanRequest.fromJson(Map<String, dynamic> json) {
    final rawVia = (json['via'] as List<dynamic>?) ?? const [];
    final via = rawVia.map(_decodePoint).toList();
    final modes = (json['segment_modes'] as List<dynamic>?)
        ?.map(
          (raw) => SegmentMode.values.firstWhere(
            (mode) => mode.value == raw,
            orElse: () => SegmentMode.any,
          ),
        )
        .toList();
    return PlanRequest(
      origin: _decodePoint(json['origin']),
      destination: _decodePoint(json['destination']),
      via: via,
      segmentModes: modes ?? List.filled(via.length + 1, SegmentMode.any),
      viaStayMinutes: [
        for (final viaJson in rawVia)
          ((viaJson as Map<String, dynamic>)['stay_minutes'] as num?)
                  ?.toInt() ??
              0,
      ],
      bikeLimitMinutes: (json['bike_limit_minutes'] as num?)?.toInt() ?? 0,
      depart: DateTime.tryParse((json['depart'] as String?) ?? '')?.toLocal(),
      arrive: DateTime.tryParse((json['arrive'] as String?) ?? '')?.toLocal(),
      originBuildingSeconds: _decodeBuildingSeconds(json['origin']),
      destinationBuildingSeconds: _decodeBuildingSeconds(json['destination']),
    );
  }

  static int _decodeBuildingSeconds(dynamic raw) =>
      ((raw as Map<String, dynamic>)['building_seconds'] as num?)?.toInt() ?? 0;

  static Place _decodePoint(dynamic raw) {
    final json = raw as Map<String, dynamic>;
    return Place(
      name: (json['name'] as String?) ?? '',
      address: '',
      latitude: (json['latitude'] as num).toDouble(),
      longitude: (json['longitude'] as num).toDouble(),
    );
  }
}
