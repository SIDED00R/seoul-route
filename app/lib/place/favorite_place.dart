import '../guide/geo.dart' as geo;
import 'place.dart';

/// 이 안이면 같은 곳으로 본다. 서버가 현재 위치에 자주 가는 곳 이름을 붙이는 거리(/places/reverse)와 같다.
const _sameSpotMeters = 50.0;

enum FavoriteKind {
  home('home', '집'),
  work('work', '회사'),
  custom('custom', '기타');

  const FavoriteKind(this.value, this.label);
  final String value;
  final String label;

  static FavoriteKind _fromValue(String value) =>
      FavoriteKind.values.firstWhere(
        (kind) => kind.value == value,
        orElse: () => FavoriteKind.custom,
      );
}

class FavoritePlace {
  const FavoritePlace({
    required this.id,
    required this.kind,
    required this.label,
    required this.place,
  });

  factory FavoritePlace.fromJson(Map<String, dynamic> json) => FavoritePlace(
    id: json['id'] as String,
    kind: FavoriteKind._fromValue(json['kind'] as String? ?? 'custom'),
    label: json['label'] as String,
    place: Place.fromJson(json['place'] as Map<String, dynamic>),
  );

  final String id;
  final FavoriteKind kind;
  final String label;
  final Place place;

  Map<String, dynamic> toInputJson() => {
    'kind': kind.value,
    'label': label,
    'place': {
      'name': place.name,
      'address': place.address,
      'category': place.category,
      'latitude': place.latitude,
      'longitude': place.longitude,
    },
  };
}

/// point 가 자주 가는 곳이면 그곳(여럿이면 가장 가까운 곳), 아니면 null.
FavoritePlace? findFavoriteAt(List<FavoritePlace> favorites, Place point) {
  FavoritePlace? nearest;
  var nearestMeters = _sameSpotMeters;
  for (final favorite in favorites) {
    final meters = geo.measureDistanceMeters(
      favorite.place.latitude,
      favorite.place.longitude,
      point.latitude,
      point.longitude,
    );
    if (meters > nearestMeters) continue;
    nearest = favorite;
    nearestMeters = meters;
  }
  return nearest;
}
