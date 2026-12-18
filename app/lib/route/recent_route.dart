import '../place/place.dart';
import 'plan_request.dart';

/// 서버에 쌓인 지난 검색 하나(GET /routes/recent). 저장해 둔 요청 그대로라 골라서 같은 검색을 다시 할 수 있다.
class RecentRoute {
  const RecentRoute({required this.request, required this.searchedAt});

  factory RecentRoute.fromJson(Map<String, dynamic> json) {
    final request = (json['request'] as Map<String, dynamic>?) ?? const {};
    Place parsePlace(Object? raw) {
      final placeJson = (raw as Map<String, dynamic>?) ?? const {};
      return Place(
        name: (placeJson['name'] as String?) ?? '',
        address: '',
        latitude: (placeJson['latitude'] as num?)?.toDouble() ?? 0,
        longitude: (placeJson['longitude'] as num?)?.toDouble() ?? 0,
      );
    }

    final rawVia = (request['via'] as List<dynamic>?) ?? const [];
    final via = rawVia.map(parsePlace).toList();
    final modes = ((request['segment_modes'] as List<dynamic>?) ?? const [])
        .map(
          (raw) => SegmentMode.values.firstWhere(
            (mode) => mode.value == raw,
            orElse: () => SegmentMode.any,
          ),
        )
        .toList();
    return RecentRoute(
      request: PlanRequest(
        origin: parsePlace(request['origin']),
        destination: parsePlace(request['destination']),
        via: via,
        // 서버는 전 구간 any 면 segment_modes 를 싣지 않는다 — 그때는 구간 수에 맞춰 any 로 채운다.
        segmentModes: modes.isEmpty
            ? List.filled(via.length + 1, SegmentMode.any)
            : modes,
        viaStayMinutes: [
          for (final viaJson in rawVia)
            ((viaJson as Map<String, dynamic>?)?['stay_minutes'] as num?)
                    ?.toInt() ??
                0,
        ],
      ),
      searchedAt: DateTime.tryParse((json['searched_at'] as String?) ?? ''),
    );
  }

  final PlanRequest request;
  final DateTime? searchedAt;

  /// "서울역 → 강남역". 이름이 없으면 좌표로 대신한다.
  String get label =>
      '${_describePlace(request.origin)} → ${_describePlace(request.destination)}';

  /// "경유 2곳 · 구간 수단 고정". 없으면 빈 문자열.
  String get note {
    final parts = <String>[];
    if (request.via.isNotEmpty) parts.add('경유 ${request.via.length}곳');
    if (request.segmentModes.any((raw) => raw != SegmentMode.any)) {
      parts.add('구간 수단 고정');
    }
    return parts.join(' · ');
  }

  static String _describePlace(Place place) => place.name.isNotEmpty
      ? place.name
      : '${place.latitude.toStringAsFixed(4)}, ${place.longitude.toStringAsFixed(4)}';
}
