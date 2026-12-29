import 'dart:async';

import 'package:flutter/material.dart';
import 'package:http/http.dart' as http;

import '../api_client.dart';
import '../display_format.dart';
import '../failure_message.dart';
import '../location/last_known_location.dart';
import '../theme/app_colors.dart';
import '../theme/app_theme.dart';
import 'place.dart';

/// 장소 검색. 입력이 멈추면 곧바로 서버(/places/search → 카카오)를 호출하고, 고르면 Place 를 돌려준다.
/// 화면을 열 때 사용자 위치를 받기 시작해, 받은 뒤의 검색부터 함께 보낸다(가까운 곳·거리 표시).
class PlaceSearchScreen extends StatefulWidget {
  const PlaceSearchScreen({super.key, required this.api, required this.title});

  final ApiClient api;
  final String title;

  @override
  State<PlaceSearchScreen> createState() => _PlaceSearchScreenState();
}

class _PlaceSearchScreenState extends State<PlaceSearchScreen> {
  /// 이 시간 동안 입력이 없으면 검색한다. 낱자를 잇달아 누르는 사이에는 부르지 않는다.
  static const _debounceDuration = Duration(milliseconds: 150);

  final _controller = TextEditingController();
  final _client = http.Client();
  Timer? _debounce;
  List<Place> _results = const [];
  String _error = '';
  bool _busy = false;
  int _generation = 0; // 마지막으로 보낸 검색
  int _shownGeneration = 0; // 결과를 보여 준 검색. 이보다 앞서 보낸 검색의 응답은 버린다.
  ({double latitude, double longitude})? _near;

  @override
  void initState() {
    super.initState();
    readLastKnownLocation().then((near) => _near = near);
  }

  void _onChanged(String query) {
    _debounce?.cancel();
    _debounce = Timer(_debounceDuration, () => _search(query.trim()));
  }

  /// 응답을 기다리는 동안 더 입력해도, 화면에 있는 것보다 나중에 보낸 검색이면 보여 준다.
  Future<void> _search(String query) async {
    final generation = ++_generation;
    if (query.isEmpty) {
      setState(() {
        _shownGeneration = generation;
        _results = const [];
        _error = '';
        _busy = false; // 진행 중이던 요청은 세대가 바뀌어 스피너를 끄지 못하므로 여기서 끈다
      });
      return;
    }
    setState(() {
      _busy = true;
      _error = '';
    });
    try {
      final places = await widget.api.searchPlaces(_client, query, near: _near);
      if (!mounted || generation < _shownGeneration) return;
      setState(() {
        _shownGeneration = generation;
        _results = places;
      });
    } catch (e) {
      if (!mounted || generation != _generation) return;
      setState(() => _error = describeFailure(e));
    } finally {
      if (mounted && generation == _generation) setState(() => _busy = false);
    }
  }

  /// 마지막으로 보낸 검색이 끝났는데 결과가 없다. 검색어를 지웠을 때는 아니다.
  bool get _foundNothing =>
      !_busy &&
      _error.isEmpty &&
      _results.isEmpty &&
      _generation > 0 &&
      _shownGeneration == _generation &&
      _controller.text.trim().isNotEmpty;

  @override
  void dispose() {
    _debounce?.cancel();
    _client.close();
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
          if (_foundNothing)
            const Padding(
              padding: EdgeInsets.all(20),
              child: Text('검색 결과가 없습니다'),
            ),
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
    onSubmitted: (query) {
      _debounce?.cancel();
      _search(query.trim());
    },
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
