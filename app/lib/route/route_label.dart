/// 서버가 이 경로를 목록에 고른 기준. 값과 순서는 backend/internal/route/labels.go 와 같다.
enum RouteLabel {
  fastest('fastest', '최소 시간'),
  fewestTransfers('fewest_transfers', '최소 환승'),
  leastWalking('least_walking', '최소 도보'),
  subwayOnly('subway_only', '지하철만'),
  busOnly('bus_only', '버스만'),
  bikeOnly('bike_only', '따릉이만'),
  walkOnly('walk_only', '도보만');

  const RouteLabel(this.value, this.text);
  final String value;
  final String text;

  /// 응답의 labels. 이 앱이 모르는 값은 뺀다.
  static List<RouteLabel> parseAll(List<String> raw) => [
    for (final label in values)
      if (raw.contains(label.value)) label,
  ];
}
