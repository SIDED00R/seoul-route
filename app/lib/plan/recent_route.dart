import '../place/place.dart';
import 'plan_request.dart';

/// 서버에 쌓인 지난 검색 하나(GET /routes/recent). 저장해 둔 요청 그대로라 골라서 같은 검색을 다시 할 수 있다.
class RecentRoute {
  const RecentRoute({required this.request, required this.searchedAt});

  factory RecentRoute.fromJson(Map<String, dynamic> json) => RecentRoute(
    request: PlanRequest.fromJson(json['request'] as Map<String, dynamic>),
    searchedAt: DateTime.tryParse((json['searched_at'] as String?) ?? ''),
  );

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
