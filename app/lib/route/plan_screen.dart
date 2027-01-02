import 'dart:async';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../api_client.dart';
import '../display_format.dart';
import '../failure_message.dart';
import '../itinerary/itinerary.dart';
import '../location/current_location.dart';
import '../place/place.dart';
import '../place/place_search_screen.dart';
import '../plan/building_seconds.dart';
import '../plan/plan_draft.dart';
import '../plan/plan_form.dart';
import '../plan/plan_request.dart';
import '../plan/plan_time_picker.dart';
import '../plan/segment_mode_sheet.dart';
import '../settings/settings_store.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'detail_screen.dart';
import 'itinerary_tile.dart';
import 'result_sort.dart';
import 'route_map.dart';

/// 경로 목록. 위에서 출발·경유(최대 5)·도착과 시각·수단을 바꾸고, 바꿀 때마다 다시 찾는다. 찾는 동안에도 화면은 먼저
/// 떠 있고, 찾은 경로는 하나를 골라 지도로 본다.
class PlanScreen extends StatefulWidget {
  const PlanScreen({
    super.key,
    required this.settings,
    required this.api,
    required this.draft,
    this.locateOnOpen,
    this.now = DateTime.now,
  });

  final Settings settings;

  /// 서버 호출. 홈과 같이 쓰는 것을 받는다(서버가 연장한 토큰을 이 객체가 들고 있다).
  final ApiClient api;

  /// 처음 검색 조건. 출발이 비어 있으면 locateOnOpen 으로 채운 뒤 찾는다.
  final PlanDraft draft;

  /// 화면을 열 때 빈 출발지를 채울 현재 위치. null 이면 채우지 않는다.
  final Future<Place> Function(ApiClient api)? locateOnOpen;

  /// 지금 시각. 출발·도착 시각의 기본값과 지난 시각 검사에 쓴다.
  final DateTime Function() now;

  @override
  State<PlanScreen> createState() => _PlanScreenState();
}

class _PlanScreenState extends State<PlanScreen> {
  /// 화면이 낮아도(가로, 분할 화면) 조건 상자와 지도에 내주지 않는 목록의 높이.
  static const _listHeightBelowForm = 170.0;
  static const _listHeightBelowMap = 110.0;

  late final PlanDraft _draft = widget.draft;
  bool _locating = false;

  PlanRequest? _request; // 지금 보여 주는 결과를 찾은 조건
  PlanResult? _result;
  DateTime? _searchedAt;
  bool _searching = false;
  String _error = '';
  int _generation = 0; // 검색 세대. 조건을 바꾼 뒤 늦게 온 이전 응답은 버린다

  ResultSort _sort = ResultSort.fastest;
  Itinerary? _selected;

  @override
  void initState() {
    super.initState();
    final locate = widget.locateOnOpen;
    if (_draft.origin == null && locate != null) {
      _fillOrigin(locate, quiet: true);
    } else {
      _search();
    }
  }

  /// 현재 위치를 출발지로 넣고 찾는다. 받는 동안 출발·도착을 맞바꿔 도착지가 비었으면 도착지로 넣고, 출발지를 직접 골랐으면
  /// 늦게 온 위치로 덮지 않는다. quiet 면 실패해도 이유를 보이지 않는다(사용자가 누른 것이 아니다).
  Future<void> _fillOrigin(
    Future<Place> Function(ApiClient api) locate, {
    bool quiet = false,
  }) async {
    final before = _draft.origin;
    setState(() {
      _locating = true;
      _error = '';
    });
    try {
      final place = await locate(widget.api);
      if (!mounted) return;
      if (identical(_draft.origin, before)) {
        _draft.origin = place;
      } else if (before == null && _draft.destination == null) {
        _draft.destination = place;
      } else {
        return;
      }
      _search();
    } catch (e) {
      if (quiet) {
        if (kDebugMode) debugPrint('origin locate failed: ${e.runtimeType}');
        return;
      }
      if (!mounted) return;
      _showLocationError(describeLocationFailure(e));
    } finally {
      if (mounted) setState(() => _locating = false);
    }
  }

  /// 찾은 목록이나 찾는 중 표시를 위치 오류가 가리지 않게 한다.
  void _showLocationError(String message) {
    if (_searching || _result != null) {
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(message)));
    } else {
      setState(() => _error = message);
    }
  }

  Future<void> _search() async {
    final generation = ++_generation;
    final request = _draft.buildRequest(
      bikeLimitMinutes: widget.settings.bikeLimitMinutes,
    );
    final at = _draft.time.at;
    final isPast = at != null && !at.isAfter(widget.now());
    setState(() {
      _request = isPast ? null : request;
      _result = null;
      _selected = null;
      _searchedAt = widget.now();
      _error = isPast ? '지난 시각입니다. 출발·도착 시각을 다시 고르세요.' : '';
      _searching = request != null && !isPast;
    });
    if (request == null || isPast) return;
    final sent = await attachBuildingSeconds(widget.api, request);
    if (!mounted || generation != _generation) return;
    PlanResult? result;
    var error = '';
    try {
      result = await widget.api.plan(sent);
    } catch (e) {
      error = describeFailure(e);
    }
    if (!mounted || generation != _generation) return;
    setState(() {
      _request = sent;
      _searching = false;
      _error = error;
      _result = result;
      _selected = _sorted.firstOrNull;
    });
  }

  List<Itinerary> get _sorted =>
      sortItineraries(_result?.itineraries ?? const [], _sort);

  /// 조건을 바꾸고 다시 찾는다.
  void _change(void Function(PlanDraft draft) change) {
    change(_draft);
    _search();
  }

  Future<void> _pickPlace(
    String title,
    void Function(PlanDraft draft, Place place) apply,
  ) async {
    final place = await Navigator.push<Place>(
      context,
      MaterialPageRoute(
        builder: (_) => PlaceSearchScreen(api: widget.api, title: title),
      ),
    );
    if (place != null && mounted) _change((draft) => apply(draft, place));
  }

  Future<void> _pickTime() async {
    final time = await showPlanTimeSheet(
      context,
      initial: _draft.time,
      arriveEnabled: _draft.arriveAllowed,
      now: widget.now,
    );
    if (time != null && mounted) _change((draft) => draft.time = time);
  }

  Future<void> _pickModes() async {
    final modes = await showSegmentModeSheet(context, _draft);
    if (modes != null && mounted) _change((draft) => draft.setModes(modes));
  }

  /// 최근 목적지는 경로를 열어 본 것만 남긴다. 조건을 바꿀 때마다 찾으므로 검색마다 남기면 거쳐 간 도착지가 쌓인다.
  void _open(PlanRequest request, Itinerary itinerary) {
    unawaited(
      widget.api.saveRecentDestination(request).catchError((Object e) {
        // 못 남겨도 경로를 보는 데는 지장이 없다
        if (kDebugMode) debugPrint('recent destination save failed: $e');
      }),
    );
    Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => DetailScreen(
          api: widget.api,
          request: request,
          itinerary: itinerary,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    resizeToAvoidBottomInset: false, // 체류 입력 창의 키보드가 뒤 화면을 누르지 않게 한다
    body: SafeArea(
      bottom: false,
      child: LayoutBuilder(
        builder: (_, constraints) => Column(
          children: [
            ConstrainedBox(
              constraints: BoxConstraints(
                maxHeight: max(0, constraints.maxHeight - _listHeightBelowForm),
              ),
              child: SingleChildScrollView(child: _buildForm()),
            ),
            Expanded(child: _buildMapAndResults()),
          ],
        ),
      ),
    ),
  );

  Widget _buildMapAndResults() => LayoutBuilder(
    builder: (_, constraints) {
      final request = _request;
      // 경유지가 많으면 위 상자가 길어지므로 지도를 낮춘다.
      final mapHeight = _draft.via.length > 2 ? 140.0 : 206.0;
      final fitsMap = constraints.maxHeight >= mapHeight + _listHeightBelowMap;
      return Column(
        children: [
          if (request != null && fitsMap)
            SizedBox(
              height: mapHeight,
              child: RouteMap(
                api: widget.api,
                request: request,
                itinerary: _selected,
                padding: const EdgeInsets.all(28),
              ),
            ),
          Expanded(child: _buildResults(request)),
        ],
      );
    },
  );

  Widget _buildForm() => PlanForm(
    draft: _draft,
    locating: _locating,
    now: widget.now,
    onPickOrigin: () =>
        _pickPlace('출발지', (draft, place) => draft.origin = place),
    onLocateOrigin: () => _fillOrigin(locateCurrentPlace),
    onPickDestination: () =>
        _pickPlace('도착지', (draft, place) => draft.destination = place),
    onSwap: () => _change((draft) => draft.swap()),
    onRemoveVia: (via) => _change((draft) => draft.removeVia(via)),
    onStayChanged: (via, minutes) =>
        _change((draft) => draft.viaStayMinutes[via] = minutes),
    onPickTime: _pickTime,
    onPickModes: _pickModes,
    onAddVia: () => _pickPlace(
      '경유지 ${_draft.via.length + 1}',
      (draft, place) => draft.addVia(place),
    ),
  );

  Widget _buildResults(PlanRequest? request) {
    if (_error.isNotEmpty) {
      return _Message(text: _error, onRetry: request == null ? null : _search);
    }
    if (_searching) return const _Searching();
    final result = _result;
    if (request == null || result == null) {
      return _Message(text: _locating ? '현재 위치를 찾고 있습니다' : '출발지와 도착지를 골라 주세요');
    }
    final itineraries = _sorted;
    if (itineraries.isEmpty) {
      return _Message(text: result.reason ?? '경로 없음', onRetry: _search);
    }
    return Column(
      children: [
        _buildSortBar(),
        Expanded(child: _buildList(request, itineraries)),
      ],
    );
  }

  Widget _buildSortBar() => Padding(
    padding: const EdgeInsets.fromLTRB(12, 0, 8, 0),
    child: Row(
      children: [
        _buildSortMenu(),
        const Spacer(),
        TextButton.icon(
          onPressed: _search,
          style: TextButton.styleFrom(foregroundColor: AppColors.secondaryText),
          iconAlignment: IconAlignment.end,
          icon: const Icon(AppIcons.refresh, size: 15),
          label: Text(
            '${formatClock(_searchedAt!)} 기준',
            style: AppTextStyles.small,
          ),
        ),
      ],
    ),
  );

  Widget _buildSortMenu() => PopupMenuButton<ResultSort>(
    tooltip: '정렬',
    initialValue: _sort,
    onSelected: (sort) => setState(() {
      _sort = sort;
      _selected = _sorted.firstOrNull;
    }),
    itemBuilder: (_) => [
      for (final sort in ResultSort.values)
        PopupMenuItem(value: sort, child: Text(sort.label)),
    ],
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 12),
      child: Row(
        children: [
          Text(_sort.label, style: AppTextStyles.strong),
          const Icon(AppIcons.chevronDown, size: 16),
        ],
      ),
    ),
  );

  Widget _buildList(PlanRequest request, List<Itinerary> itineraries) {
    final stayMinutes = itineraries.first.stayMinutes;
    return ListView(
      padding: EdgeInsets.only(bottom: MediaQuery.paddingOf(context).bottom),
      children: [
        if (stayMinutes > 0)
          _buildNote('소요 시간에 경유지 체류 ${formatStay(stayMinutes)}이 들어 있습니다'),
        for (final itinerary in itineraries)
          ItineraryTile(
            itinerary: itinerary,
            selected: identical(itinerary, _selected),
            onSelect: () => setState(() => _selected = itinerary),
            onOpen: () => _open(request, itinerary),
          ),
      ],
    );
  }

  Widget _buildNote(String text) => Padding(
    padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 10),
    child: Text(text, style: AppTextStyles.small),
  );
}

class _Searching extends StatelessWidget {
  const _Searching();

  @override
  Widget build(BuildContext context) => const Column(
    children: [
      LinearProgressIndicator(minHeight: 3),
      SizedBox(height: 28),
      Text('경로를 찾고 있습니다', style: AppTextStyles.strong),
    ],
  );
}

class _Message extends StatelessWidget {
  const _Message({required this.text, this.onRetry});

  final String text;
  final VoidCallback? onRetry;

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    padding: EdgeInsets.fromLTRB(
      28,
      28,
      28,
      28 + MediaQuery.paddingOf(context).bottom,
    ),
    child: Column(
      spacing: 14,
      children: [
        Text(text, textAlign: TextAlign.center),
        if (onRetry != null)
          FilledButton.tonal(onPressed: onRetry, child: const Text('다시 찾기')),
      ],
    ),
  );
}
