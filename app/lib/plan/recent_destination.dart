import '../place/place.dart';
import 'plan_request.dart';

/// 최근에 찾아간 목적지 하나(GET /routes/recent). 서버는 마지막으로 열어 본 경로의 검색 조건을 주고, 그 도착지만 쓴다.
class RecentDestination {
  const RecentDestination({required this.place, required this.searchedAt});

  factory RecentDestination.fromJson(Map<String, dynamic> json) =>
      RecentDestination(
        place: PlanRequest.fromJson(json['request'] as Map<String, dynamic>)
            .destination,
        searchedAt: DateTime.tryParse((json['searched_at'] as String?) ?? ''),
      );

  final Place place;
  final DateTime? searchedAt;

  /// 장소 이름. 이름이 없으면 좌표로 대신한다.
  String get label => place.name.isNotEmpty
      ? place.name
      : '${place.latitude.toStringAsFixed(4)}, ${place.longitude.toStringAsFixed(4)}';
}
