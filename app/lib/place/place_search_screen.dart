import 'dart:async';

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../auth/login_expired_message.dart';
import '../location/last_known_location.dart';
import '../route/distance.dart';
import '../theme/app_colors.dart';
import '../theme/app_theme.dart';
import 'place.dart';

/// 장소 검색. 입력 후 400ms 뒤 서버(/places/search → 카카오)를 호출하고, 고르면 Place 를 돌려준다.
/// 화면을 열 때 사용자 위치를 받기 시작해, 받은 뒤의 검색부터 함께 보낸다(가까운 곳·거리 표시).
class PlaceSearchScreen extends StatefulWidget {
  const PlaceSearchScreen({super.key, required this.api, required this.title});

  final ApiClient api;
  final String title;

  @override
  State<PlaceSearchScreen> createState() => _PlaceSearchScreenState();
}

class _PlaceSearchScreenState extends State<PlaceSearchScreen> {
  final _controller = TextEditingController();
  Timer? _debounce;
  List<Place> _results = const [];
  String _error = '';
  bool _busy = false;
  int _generation = 0; // 검색 세대. 늦게 도착한 이전 요청의 응답은 버린다.
  ({double latitude, double longitude})? _near;

  @override
  void initState() {
    super.initState();
    readLastKnownLocation().then((near) => _near = near);
  }

  void _onChanged(String query) {
    _debounce?.cancel();
    _debounce = Timer(
      const Duration(milliseconds: 400),
      () => _search(query.trim()),
    );
  }

  Future<void> _search(String query) async {
    final generation = ++_generation;
    if (query.isEmpty) {
      setState(() {
        _results = const [];
        _busy = false; // 진행 중이던 요청은 세대가 바뀌어 스피너를 끄지 못하므로 여기서 끈다
      });
      return;
    }
    setState(() {
      _busy = true;
      _error = '';
    });
    try {
      final places = await widget.api.searchPlaces(query, near: _near);
      if (!mounted || generation != _generation) return;
      setState(() => _results = places);
    } catch (e) {
      if (!mounted || generation != _generation) return;
      setState(
        () => _error = e is ApiException && e.status == 401
            ? loginExpiredMessage
            : '검색 실패: $e',
      );
    } finally {
      if (mounted && generation == _generation) setState(() => _busy = false);
    }
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(titleSpacing: 0, title: _buildSearchField()),
      body: Column(
        children: [
          SizedBox(
            height: 3,
            child: _busy ? const LinearProgressIndicator() : const Divider(),
          ),
          if (_error.isNotEmpty)
            Padding(padding: const EdgeInsets.all(20), child: Text(_error)),
          Expanded(
            child: ListView.separated(
              itemCount: _results.length,
              separatorBuilder: (_, _) => const Divider(indent: 20),
              itemBuilder: (context, i) => _buildResultTile(_results[i]),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildSearchField() => TextField(
    controller: _controller,
    autofocus: true,
    textInputAction: TextInputAction.search,
    onChanged: _onChanged,
    onSubmitted: (query) => _search(query.trim()),
    style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w600),
    decoration: InputDecoration(
      hintText: '${widget.title} 검색',
      hintStyle: const TextStyle(color: AppColors.faintIcon),
      border: InputBorder.none,
    ),
  );

  Widget _buildResultTile(Place place) => ListTile(
    contentPadding: const EdgeInsets.symmetric(horizontal: 20),
    title: Text(place.name),
    subtitle: Text(
      [if (place.category.isNotEmpty) place.category, place.address].join('\n'),
      style: AppTextStyles.small,
    ),
    trailing: place.distanceMeters == null
        ? null
        : Text(
            formatDistance(place.distanceMeters!),
            style: AppTextStyles.small,
          ),
    onTap: () => Navigator.pop(context, place),
  );
}
