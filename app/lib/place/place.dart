/// 장소 검색 결과 한 건. 백엔드 /places/search 응답과 1:1.
class Place {
  const Place({
    required this.name,
    required this.address,
    required this.latitude,
    required this.longitude,
    this.category = '',
    this.distanceMeters,
  });

  final String name;
  final String address;
  final String category;
  final double latitude;
  final double longitude;

  /// 검색 요청에 보낸 위치에서 직선거리(m). 위치 없이 검색했으면 null.
  final int? distanceMeters;

  factory Place.fromJson(Map<String, dynamic> json) => Place(
    name: json['name'] as String,
    address: (json['address'] as String?) ?? '',
    category: (json['category'] as String?) ?? '',
    latitude: (json['latitude'] as num).toDouble(),
    longitude: (json['longitude'] as num).toDouble(),
    distanceMeters: (json['distance_meters'] as num?)?.toInt(),
  );
}
