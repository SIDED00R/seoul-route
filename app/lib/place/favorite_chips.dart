import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../api_client.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import 'favorite_icon.dart';
import 'favorite_place.dart';
import 'favorite_places_screen.dart';
import 'place.dart';

/// 홈 지도 위에 가로로 늘어선 자주 가는 곳. 누르면 그곳을 도착지로 넘기고, 끝의 버튼은 관리 화면을 연다.
class FavoriteChips extends StatefulWidget {
  const FavoriteChips({super.key, required this.api, required this.onPick});

  final ApiClient api;
  final void Function(Place place) onPick;

  @override
  State<FavoriteChips> createState() => _FavoriteChipsState();
}

class _FavoriteChipsState extends State<FavoriteChips> {
  List<FavoritePlace>? _favorites;
  String _error = '';
  int _generation = 0; // 조회 세대. 요청이 겹치면 마지막 것만 화면에 반영한다

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void didUpdateWidget(FavoriteChips old) {
    super.didUpdateWidget(old);
    if (widget.api.token == old.api.token &&
        widget.api.baseUrl == old.api.baseUrl) {
      return;
    }
    // 계정이나 서버가 바뀌면 남아 있는 목록은 남의 것이다. 먼저 비우고 새로 받는다.
    _favorites = null;
    _load();
  }

  Future<void> _load() async {
    final generation = ++_generation;
    List<FavoritePlace>? favorites;
    var error = '';
    try {
      favorites = await widget.api.fetchFavoritePlaces();
    } catch (e) {
      if (kDebugMode) debugPrint('favorites load failed: ${e.runtimeType}');
      // 로그인이 만료됐다는 안내는 아래 시트의 최근 목적지가 같은 화면에 보여 준다.
      final isLoginExpired = e is ApiException && e.status == 401;
      error = isLoginExpired ? '' : '자주 가는 곳을 못 받았습니다. 눌러서 다시 받기';
    }
    if (!mounted || generation != _generation) return;
    setState(() {
      _favorites = favorites ?? _favorites;
      _error = error;
    });
  }

  Future<void> _manage() async {
    await Navigator.push<void>(
      context,
      MaterialPageRoute(builder: (_) => FavoritePlacesScreen(api: widget.api)),
    );
    if (mounted) await _load();
  }

  @override
  Widget build(BuildContext context) {
    final favorites = _favorites;
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 4),
      child: Row(
        spacing: 7,
        children: [
          if (_error.isNotEmpty)
            _Chip(icon: AppIcons.alert, label: _error, onTap: _load),
          for (final favorite in favorites ?? const <FavoritePlace>[])
            _Chip(
              icon: resolveFavoriteIcon(favorite.kind),
              label: favorite.label,
              onTap: () => widget.onPick(favorite.place),
            ),
          if (favorites != null)
            _Chip(
              icon: favorites.isEmpty ? AppIcons.add : AppIcons.edit,
              label: favorites.isEmpty ? '자주 가는 곳 추가' : '편집',
              onTap: _manage,
            ),
        ],
      ),
    );
  }
}

class _Chip extends StatelessWidget {
  const _Chip({required this.icon, required this.label, required this.onTap});

  final IconData icon;
  final String label;
  final VoidCallback onTap;

  static const _radius = BorderRadius.all(Radius.circular(18));

  @override
  Widget build(BuildContext context) => DecoratedBox(
    decoration: const BoxDecoration(
      borderRadius: _radius,
      boxShadow: [
        BoxShadow(color: AppColors.shadow, blurRadius: 5, offset: Offset(0, 1)),
      ],
    ),
    child: Material(
      color: AppColors.surface,
      borderRadius: _radius,
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(11, 8, 14, 8),
          child: Row(
            spacing: 5,
            children: [
              Icon(icon, size: 17, color: AppColors.secondaryText),
              Text(
                label,
                style: const TextStyle(
                  fontSize: 13.5,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}
