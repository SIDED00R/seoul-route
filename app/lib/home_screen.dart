import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import 'api_client.dart';
import 'application_task.dart';
import 'build_environment.dart';
import 'departure/departure_alarm.dart';
import 'departure/departure_alarm_card.dart';
import 'guide/active_guide.dart';
import 'guide/current_guide_card.dart';
import 'guide/guide_restore.dart';
import 'guide/trace/unsent_traces.dart';
import 'location/current_location.dart';
import 'location/last_known_location.dart';
import 'map/app_map.dart';
import 'map/app_map_controller.dart';
import 'map/map_layers.dart';
import 'map/map_markers.dart';
import 'map/map_overlays.dart';
import 'place/favorite_chips.dart';
import 'place/place.dart';
import 'place/place_search_screen.dart';
import 'plan/plan_draft.dart';
import 'plan/recent_destinations_section.dart';
import 'route/detail_screen.dart';
import 'route/plan_screen.dart';
import 'settings/settings_screen.dart';
import 'settings/settings_store.dart';
import 'theme/app_colors.dart';
import 'theme/app_icons.dart';
import 'theme/app_theme.dart';

/// 홈. 내 주변 지도 위에 도착지 검색창과 자주 가는 곳을 얹고, 아래 시트에 현재 안내와 최근 목적지를 둔다. 안내는 화면이
/// 아니라 세션이 들고 있어(ActiveGuide) 안내 중에도 여기서 다른 경로를 찾아볼 수 있다.
class HomeScreen extends StatefulWidget {
  const HomeScreen({
    super.key,
    required this.settings,
    this.locateOnOpen = locateCurrentPlaceQuietly,
    this.settingsStore = const SettingsStore(),
    this.restore = restoreGuide,
  });

  final Settings settings;
  final SettingsStore settingsStore;

  /// 사용자가 누르지 않아도 받는 현재 위치. 홈 지도와 경로 목록의 빈 출발지에 쓴다. null 이면 받지 않는다.
  final Future<Place> Function(ApiClient api)? locateOnOpen;

  /// 디스크에 남은 안내를 되살린다. 테스트가 가짜로 바꾼다.
  final Future<bool> Function(ApiClient api) restore;

  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> {
  static const _seoulCityHall = LatLng(37.5665, 126.978);
  static const _zoom = 15.0;
  static const _sheetFraction = 0.34; // 처음 열렸을 때 시트가 차지하는 몫

  /// 홈이 받아 둔 현재 위치를 그대로 쓰는 시간. 지나면 경로를 찾을 때와 앱에 돌아왔을 때 다시 받는다.
  static const _hereLifetime = Duration(minutes: 1);

  late Settings _settings = widget.settings;

  /// 홈과 그 아래 화면, 되살린 안내가 함께 쓴다. 서버가 연장한 토큰을 이 객체가 들고 있으므로 빌드마다가 아니라
  /// 설정을 저장할 때만 새로 만든다.
  late ApiClient _api = _createApiClient(_settings);

  final AppMapController _map = AppMapController();
  Place? _here;
  DateTime? _locatedAt;
  bool _locating = false;
  bool _movedByHand = false; // 손으로 옮긴 지도는 누르지 않은 위치 갱신이 끌고 가지 않는다
  late final AppLifecycleListener _lifecycle;

  /// 다른 화면에서 돌아온 횟수. 돌아올 때마다 최근 목적지를 새로 받게 하는 신호다.
  int _returnCount = 0;

  @override
  void initState() {
    super.initState();
    _lifecycle = AppLifecycleListener(onResume: _onResume);
    unawaited(_restoreDeparture());
    if (!_settings.ready) return;
    // 앱이 죽어 있는 동안에도 안내는 끝나지 않는다 — 남아 있으면 이어받는다.
    unawaited(widget.restore(_api));
    unawaited(const UnsentTraces().send(_api));
    unawaited(_locateQuietly());
  }

  void _onResume() {
    _refreshOldLocation();
    unawaited(DepartureAlarms.instance.dropExpired());
    if (_settings.ready) unawaited(const UnsentTraces().send(_api));
  }

  Future<void> _restoreDeparture() async {
    final alarms = DepartureAlarms.instance;
    await alarms.load();
    await alarms.listenOpened(() {
      final alarm = alarms.current.value;
      if (alarm != null) _openDeparture(alarm);
    });
  }

  void _openDeparture(DepartureAlarm alarm) {
    if (!mounted) return;
    unawaited(
      Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => DetailScreen(
            api: _api,
            request: alarm.request,
            itinerary: alarm.itinerary,
          ),
        ),
      ),
    );
  }

  @override
  void dispose() {
    _lifecycle.dispose();
    _map.dispose();
    super.dispose();
  }

  ApiClient _createApiClient(Settings settings) => ApiClient(
    baseUrl: settings.baseUrl,
    token: settings.token,
    tokenStorage: widget.settingsStore.tokenStorage,
  );

  bool get _isHereFresh {
    final locatedAt = _locatedAt;
    return locatedAt != null &&
        DateTime.now().difference(locatedAt) < _hereLifetime;
  }

  /// 앱에 돌아왔을 때 떠나기 전 위치가 지도에 남아 있지 않게 한다.
  void _refreshOldLocation() {
    if (_here != null && !_isHereFresh) unawaited(_locateQuietly());
  }

  /// 사용자가 누르지 않았을 때 쓴다. 못 받아도 알리지 않는다.
  Future<void> _locateQuietly() async {
    final locate = widget.locateOnOpen;
    if (locate == null) return;
    unawaited(_moveToLastKnown());
    try {
      _showHere(await locate(_api));
    } catch (e) {
      // 지도는 있던 자리에 그대로 둔다
      if (kDebugMode) debugPrint('home locate failed: ${e.runtimeType}');
    }
  }

  /// 정확한 위치는 몇 초 걸린다. 그동안 지도에 폰이 기억하는 마지막 위치 둘레를 보여 준다.
  Future<void> _moveToLastKnown() async {
    final last = await readLastKnownLocation();
    if (!mounted || last == null || _here != null || _movedByHand) return;
    _moveMap(LatLng(last.latitude, last.longitude));
  }

  Future<void> _locate() async {
    setState(() => _locating = true);
    try {
      final place = await locateCurrentPlace(_api);
      _movedByHand = false; // 직접 눌렀으니 받는 동안 지도를 옮겼어도 내 위치로 간다
      _showHere(place);
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(describeLocationFailure(e))));
    } finally {
      if (mounted) setState(() => _locating = false);
    }
  }

  void _showHere(Place place) {
    if (!mounted) return;
    setState(() {
      _here = place;
      _locatedAt = DateTime.now();
    });
    if (!_movedByHand) _moveMap(LatLng(place.latitude, place.longitude));
  }

  /// point 를 시트가 가리지 않는 자리의 가운데에 둔다.
  void _moveMap(LatLng point) {
    final sheetHeight = MediaQuery.sizeOf(context).height * _sheetFraction;
    _map.moveTo(point, zoom: _zoom, offset: Offset(0, -sheetHeight / 2));
  }

  Future<void> _openSettings() async {
    final settings = await Navigator.push<Settings>(
      context,
      MaterialPageRoute(
        builder: (_) => SettingsScreen(
          // 저장하면 토큰 칸의 값이 저장소에 들어간다. 그래서 앱을 켤 때 읽은 토큰이 아니라
          // 지금 쓰는(서버가 연장했을 수 있는) 토큰을 넘긴다.
          initial: _settings.copyWithToken(_api.token),
          settingsStore: widget.settingsStore,
        ),
      ),
    );
    if (settings != null) {
      setState(() {
        _settings = settings;
        _api = _createApiClient(settings);
      });
      if (settings.ready && _here == null) await _locateQuietly();
    }
  }

  Future<void> _searchDestination() async {
    final place = await Navigator.push<Place>(
      context,
      MaterialPageRoute(
        builder: (_) => PlaceSearchScreen(api: _api, title: '도착지'),
      ),
    );
    if (place != null && mounted) await _goTo(place);
  }

  Future<void> _goTo(Place destination) async {
    final draft = PlanDraft(
      origin: _isHereFresh ? _here : null,
      destination: destination,
    );
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => PlanScreen(
          settings: _settings,
          api: _api,
          draft: draft,
          locateOnOpen: widget.locateOnOpen,
        ),
      ),
    );
    if (mounted) setState(() => _returnCount++);
  }

  @override
  Widget build(BuildContext context) => RunningGuideBuilder(
    builder: (context, session, child) => PopScope(
      // 안내 중에는 뒤로가기로 앱을 끝내지 않는다. 대신 뒤로 보낸다.
      canPop: session == null,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) unawaited(moveApplicationToBack());
      },
      child: child!,
    ),
    child: Scaffold(
      resizeToAvoidBottomInset: false,
      body: LayoutBuilder(
        builder: (_, constraints) =>
            _buildLayers(constraints.maxHeight * _sheetFraction),
      ),
    ),
  );

  Widget _buildLayers(double sheetHeight) => Stack(
    children: [
      _buildMap(),
      MapAttribution(map: _map, bottom: sheetHeight),
      const StatusBarHaze(),
      SafeArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            const SizedBox(height: 10),
            _SearchBar(
              onSearch: _settings.ready ? _searchDestination : _openSettings,
              onOpenSettings: _openSettings,
            ),
            const SizedBox(height: 6),
            if (_settings.ready) FavoriteChips(api: _api, onPick: _goTo),
          ],
        ),
      ),
      if (_settings.ready)
        Positioned(
          right: 14,
          bottom: sheetHeight + 14,
          child: MapRoundButton(
            icon: AppIcons.currentLocation,
            tooltip: '현재 위치',
            onPressed: _locating ? null : _locate,
          ),
        ),
      _buildSheet(),
    ],
  );

  Widget _buildMap() {
    final here = _here;
    return AppMap(
      api: _settings.ready ? _api : null,
      controller: _map,
      initialFit: const CameraFit.coordinates(
        coordinates: [_seoulCityHall],
        maxZoom: _zoom,
      ),
      marks: [
        if (here != null)
          buildMyLocationMarker(LatLng(here.latitude, here.longitude)),
      ],
      onMovedByHand: () => _movedByHand = true,
    );
  }

  Widget _buildSheet() => DraggableScrollableSheet(
    initialChildSize: _sheetFraction,
    minChildSize: 0.12,
    maxChildSize: 0.8,
    snap: true,
    snapSizes: const [_sheetFraction],
    builder: (context, controller) => MapSheetSurface(
      child: ListView(
        controller: controller,
        padding: EdgeInsets.only(bottom: MediaQuery.paddingOf(context).bottom),
        children: [
          const SheetGrip(),
          const CurrentGuideCard(),
          DepartureAlarmCard(onOpen: _openDeparture),
          if (_settings.ready)
            RecentDestinationsSection(
              api: _api,
              refreshKey: _returnCount,
              onPick: _goTo,
            )
          else
            _SetupPrompt(onOpenSettings: _openSettings),
        ],
      ),
    ),
  );
}

/// 지도 위 도착지 검색창. 누르면 검색 화면이 열린다.
class _SearchBar extends StatelessWidget {
  const _SearchBar({required this.onSearch, required this.onOpenSettings});

  final VoidCallback onSearch;
  final VoidCallback onOpenSettings;

  static const _radius = BorderRadius.all(Radius.circular(14));

  @override
  Widget build(BuildContext context) => Container(
    height: 52,
    margin: const EdgeInsets.symmetric(horizontal: 14),
    decoration: const BoxDecoration(
      borderRadius: _radius,
      boxShadow: [
        BoxShadow(
          color: AppColors.shadow,
          blurRadius: 10,
          offset: Offset(0, 2),
        ),
      ],
    ),
    child: Material(
      color: AppColors.surface,
      borderRadius: _radius,
      clipBehavior: Clip.antiAlias,
      child: InkWell(onTap: onSearch, child: _buildContent()),
    ),
  );

  Widget _buildContent() => Row(
    children: [
      const SizedBox(width: 15),
      const Icon(AppIcons.search, size: 22, color: AppColors.primary),
      const SizedBox(width: 10),
      const Expanded(
        child: Text(
          '어디로 갈까요?',
          style: TextStyle(
            fontSize: 16,
            fontWeight: FontWeight.w600,
            color: AppColors.secondaryText,
          ),
        ),
      ),
      IconButton(
        tooltip: '설정',
        onPressed: onOpenSettings,
        icon: const Icon(AppIcons.settings, color: AppColors.faintIcon),
      ),
      const SizedBox(width: 4),
    ],
  );
}

/// 서버 주소나 토큰이 없을 때 시트에 보이는 안내.
class _SetupPrompt extends StatelessWidget {
  const _SetupPrompt({required this.onOpenSettings});

  final VoidCallback onOpenSettings;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.all(20),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 14,
      children: [
        const Text(
          BuildEnvironment.isProduction
              ? '설정에서 Google 계정으로 로그인하세요.'
              : '서버 주소와 토큰을 먼저 설정하세요.',
          style: AppTextStyles.strong,
        ),
        FilledButton(
          style: wideButtonStyle,
          onPressed: onOpenSettings,
          child: const Text('설정 열기'),
        ),
      ],
    ),
  );
}
