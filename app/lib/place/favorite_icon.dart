import 'package:flutter/widgets.dart';

import '../theme/app_icons.dart';
import 'favorite_place.dart';

/// 자주 가는 곳의 종류 아이콘.
IconData resolveFavoriteIcon(FavoriteKind kind) => switch (kind) {
  FavoriteKind.home => AppIcons.home,
  FavoriteKind.work => AppIcons.building,
  FavoriteKind.custom => AppIcons.star,
};
