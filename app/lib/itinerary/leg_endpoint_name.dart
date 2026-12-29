import '../plan/plan_request.dart';

/// OTP 는 출발·도착을 "Origin"/"Destination" 으로 돌려준다. 구간 분할 경로에서는 경유지도 그렇게 오므로
/// 좌표가 가장 가까운 지점(출발·경유·도착)의 이름으로 바꾼다. 상세·안내 화면과 안내 중 도보 재탐색이 같이 쓴다.
String resolveLegEndpointName(
  PlanRequest request,
  String name,
  double latitude,
  double longitude,
) {
  if (name != 'Origin' && name != 'Destination') return name;
  final candidates = [request.origin, ...request.via, request.destination];
  var best = candidates.first;
  var bestSquared = double.infinity;
  for (final candidate in candidates) {
    final squared =
        (candidate.latitude - latitude) * (candidate.latitude - latitude) +
        (candidate.longitude - longitude) * (candidate.longitude - longitude);
    if (squared < bestSquared) {
      bestSquared = squared;
      best = candidate;
    }
  }
  return best.name;
}
