import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:kakao_map_sdk/kakao_map_sdk.dart' as kakao;
import 'package:latlong2/latlong.dart';

import '../build_environment.dart';
import '../theme/app_colors.dart';
import 'app_map_controller.dart';
import 'kakao_map_overlays.dart';

/// 카카오 지도를 쓰는 빌드(네이티브 앱 키가 있는 빌드)면 SDK 를 켠다. 첫 지도보다 먼저 불러야 한다.
Future<void> initializeKakaoMap() async {
  const key = BuildEnvironment.kakaoNativeAppKey;
  if (key.isNotEmpty) await kakao.KakaoMapSdk.instance.initialize(key);
}

/// 카카오 지도. 안드로이드 뷰로 그려져 flutter_map 의 층을 얹을 수 없으므로 선과 표시를 SDK 의 것으로 옮겨 그린다.
///
/// 앱을 떠날 때 다른 화면에 덮여 있는 지도는 없애고, 그 화면이 걷히면 보던 자리로 다시 만든다. 앱으로 돌아올 때 덮인
/// 지도까지 모두 다시 켜져 그만큼 늦어지기 때문이다.
class KakaoMapView extends StatefulWidget {
  const KakaoMapView({
    super.key,
    required this.controller,
    required this.initialFit,
    required this.lines,
    required this.marks,
    required this.closeUpMarks,
    required this.onMovedByHand,
  });

  final AppMapController controller;
  final CameraFit initialFit;
  final List<Polyline> lines;
  final List<Marker> marks;
  final List<Marker> closeUpMarks;
  final VoidCallback? onMovedByHand;

  @override
  State<KakaoMapView> createState() => _KakaoMapViewState();
}

class _KakaoMapViewState extends State<KakaoMapView> implements MapEngine {
  /// 준비된 지도와 그 위의 그림. 준비 전이거나 없앴으면 null.
  kakao.KakaoMapController? _map;
  KakaoMapOverlays? _overlays;

  /// 지금 비추는 카메라. SDK 의 카메라를 flutter_map 의 배율로 옮긴 것이다. 처음 그리기 전에는 null.
  MapCamera? _camera;

  /// 이 화면을 덮는 화면의 전환. 다 덮으면 completed 다.
  Animation<double>? _covering;
  late bool _absent = !_appInFront; // 지도를 아직 만들지 않았거나 없앴는지
  int _mapNumber = 0; // 바꾸면 지도를 새로 만든다
  bool _hidden = false; // 앱이 화면에서 사라졌는지
  bool _movedWhileHidden = false;
  int _movesLeft = 0; // 보낸 카메라 명령 가운데 SDK 가 아직 처리하지 않은 수
  bool _dotsErased = false; // 카메라를 옮겨 점선의 점이 지워졌을 수 있는지
  int _shrink = 0; // 지도의 높이를 줄이는 화면 픽셀 수(_reconnect)
  bool _stale = false; // 준비되기 전에 앱이 멈춘 지도인지(_replaceIfStale)
  Timer? _settling; // 돌아온 뒤 지도를 다시 연결하거나 없애도 될 때를 기다리는 중
  late final AppLifecycleListener _lifecycle;

  static bool get _appInFront =>
      WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;

  @override
  void initState() {
    super.initState();
    _lifecycle = AppLifecycleListener(
      // 이 다음 단계(hidden)부터는 화면을 다시 그리지 않아 지도를 없앨 수 없다.
      onInactive: _onInactive,
      onHide: _onHide,
      onShow: _onShow,
      onResume: _onResume,
    );
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final covering = ModalRoute.of(context)?.secondaryAnimation;
    if (identical(covering, _covering)) return;
    _covering?.removeStatusListener(_onCovering);
    _covering = covering?..addStatusListener(_onCovering);
  }

  @override
  void didUpdateWidget(KakaoMapView old) {
    super.didUpdateWidget(old);
    _showOverlays();
  }

  @override
  void dispose() {
    _lifecycle.dispose();
    _settling?.cancel();
    _covering?.removeStatusListener(_onCovering);
    widget.controller.detach(this);
    super.dispose();
  }

  bool get _covered => _covering?.status == AnimationStatus.completed;

  void _onInactive() {
    if (_covered && !(_settling?.isActive ?? false)) _dropMap();
    if (!_absent && _map == null) _stale = true;
  }

  void _dropMap() {
    if (_absent) return;
    widget.controller.detach(this);
    _map = null;
    _overlays = null;
    setState(() => _absent = true);
  }

  void _onCovering(AnimationStatus status) => _createMap();

  /// 번호를 바꿔 늘 새로 만든다. 없앤 뒤 화면을 다시 그리기 전에 앱이 숨었으면 옛 지도가 아직 남아 있다.
  void _createMap() {
    if (!_absent || !_appInFront || _covered) return;
    setState(() {
      _absent = false;
      _stale = false;
      _mapNumber++;
    });
  }

  void _onHide() {
    _hidden = true;
    _settling?.cancel();
  }

  /// 화면 분할에서 다른 앱을 쓰고 있으면 onResume 이 오지 않는다. 보통은 4초 안에 오고 그때 다시 연결하므로, 그보다 오래
  /// 오지 않을 때만 여기서 한다. 두 번 다시 연결하면 앱이 몇 초 멈추기도 한다(실측).
  void _onShow() {
    _hidden = false;
    if (_movedWhileHidden) _sendCamera();
    _settling?.cancel();
    _settling = Timer(const Duration(seconds: 5), _reconnect);
  }

  void _onResume() {
    _reconnect();
    _createMap();
  }

  /// 앱으로 돌아오면 Flutter 엔진은 지도를 담은 가상 화면을 없애고 같은 버퍼에 새로 만든다. 옛것이 늦게 정리되면 새것이
  /// 버퍼에 연결되지 않아 지도가 비거나 멈춘다(실측). 크기가 바뀌면 엔진이 새 버퍼를 만들므로 높이를 조금 바꾼다. 한
  /// 프레임에 두 번 불려도 크기가 바뀌게 세 값을 돈다.
  ///
  /// 크기를 바꾼 직후 그 지도를 없애면 엔진이 뒤늦게 크기를 물으며 앱을 끄므로(실측) 없애는 일은 1초 뒤로 미룬다.
  void _reconnect() {
    setState(() => _shrink = (_shrink + 1) % 3);
    _settling?.cancel();
    _settling = Timer(const Duration(seconds: 1), _replaceIfStale);
  }

  /// 앱이 멈춘 뒤에 안드로이드 뷰가 만들어진 지도는 앱이 돌아와도 SDK 가 되살리지 않아 검게 남는다(실측). 뷰가 언제
  /// 만들어졌는지 여기서는 알 수 없어, 준비되기 전에 앱이 멈춘 지도는 모두 새로 만든다.
  void _replaceIfStale() {
    if (!_stale || !_appInFront) return;
    _dropMap();
    _createMap();
  }

  void _onReady(kakao.KakaoMapController map) {
    if (!mounted || _absent) return;
    _movesLeft = 0;
    _map = map;
    _overlays = KakaoMapOverlays(
      map,
      pixelRatio: MediaQuery.devicePixelRatioOf(context),
    );
    // 기울이면 가려지지 않은 자리를 재는 계산이 맞지 않는다.
    unawaited(map.setGesture(kakao.GestureType.tilt, false));
    moveCamera((current) => current);
    widget.controller.attach(this);
    _showOverlays();
  }

  void _showOverlays() => unawaited(
    _overlays?.show(
      lines: widget.lines,
      marks: widget.marks,
      closeUpMarks: widget.closeUpMarks,
    ),
  );

  /// 앱이 보이지 않는 동안에는 카메라만 계산해 두고 돌아올 때 한 번 보낸다. SDK 는 멈춘 동안 받은 명령을 모두 쌓아 두었다가
  /// 돌아온 뒤 차례로 처리해, 화면을 끄고 오래 안내받으면 지도가 늦게 따라온다.
  @override
  void moveCamera(CameraMove move) {
    _camera = move(_camera!);
    if (_hidden) {
      _movedWhileHidden = true;
    } else {
      _sendCamera();
    }
  }

  /// _camera 가 비추는 범위의 두 모서리를 화면에 꽉 차게 맞춘다. SDK 의 확대 단계는 정수라 단계로는 정확히 맞출 수 없다.
  /// 손으로 돌려 둔 지도는 모서리가 어긋나므로 먼저 북쪽을 위로 되돌린다.
  void _sendCamera() {
    _movedWhileHidden = false;
    _dotsErased = true;
    final bounds = _camera!.visibleBounds;
    _send(kakao.CameraUpdate.rotate(0));
    _send(
      kakao.CameraUpdate.fitMapPoints([
        toKakaoPoint(bounds.northWest),
        toKakaoPoint(bounds.southEast),
      ], padding: 0),
    );
  }

  void _send(kakao.CameraUpdate update) {
    final map = _map;
    if (map == null) return;
    _movesLeft++;
    unawaited(map.moveCamera(update));
  }

  /// SDK 는 카메라 명령을 하나 처리할 때마다 움직인 것이 없어도 끝났다고 알린다.
  void _onMoveEnd() {
    if (_movesLeft > 0) _movesLeft--;
    if (_movesLeft == 0 && _dotsErased) unawaited(_restoreDots());
  }

  /// SDK 는 선을 새로 그린 뒤 처음 카메라를 옮기면 점선의 점을 지우고, 다음 카메라 명령이 와야 다시 그린다. 그래서 보이는
  /// 것을 바꾸지 않는 명령(기울기는 늘 0)을 보낸 명령이 모두 처리되고 잠시 뒤에 하나 더 보낸다. 바로 보내거나, 앱으로
  /// 돌아온 직후처럼 SDK 가 밀린 명령을 몰아서 처리하면 점이 돌아오지 않는다(실측).
  Future<void> _restoreDots() async {
    _dotsErased = false;
    await Future<void>.delayed(const Duration(milliseconds: 300));
    if (mounted) _send(kakao.CameraUpdate.tilt(0));
  }

  /// 손으로 옮긴 자리와 배율을 _camera 에 담는다. 배율은 지도를 돌려도 변하지 않는 화면 대각선의 길이로 구한다.
  Future<void> _rememberCamera() async {
    final map = _map;
    final camera = _camera;
    if (map == null || camera == null) return;
    final size = camera.nonRotatedSize * MediaQuery.devicePixelRatioOf(context);
    final start = await map.fromScreenPoint(0, 0);
    // 묻는 사이에 지도가 없어졌으면 더 물을 수 없다.
    if (start == null || !mounted || _map != map) return;
    // 화면 밖을 물으면 null 이 온다.
    final end = await map.fromScreenPoint(
      size.width.floor() - 1,
      size.height.floor() - 1,
    );
    // 묻는 사이에 앱이 지도를 옮겼으면 그쪽이 맞다.
    if (end == null || !identical(camera, _camera)) return;
    final from = camera.projectAtZoom(LatLng(start.latitude, start.longitude));
    final to = camera.projectAtZoom(LatLng(end.latitude, end.longitude));
    _camera = camera.withPosition(
      center: camera.unprojectAtZoom((from + to) / 2),
      zoom: camera.getScaleZoom(
        camera.nonRotatedSize.bottomRight(Offset.zero).distance /
            (to - from).distance,
      ),
    );
  }

  /// 만들자마자 없앤 지도의 크기를 Flutter 엔진이 뒤늦게 물으며 앱을 끄므로(실측) 조금 기다렸다가 바꾼다.
  Future<void> _giveUp() async {
    await Future<void>.delayed(const Duration(seconds: 1));
    if (mounted) widget.controller.giveUpKakao();
  }

  @override
  void placeLogo(LogoPlace place) {
    final box = context.findRenderObject();
    if (box is! RenderBox || !place.area.attached) return;
    final local = box.globalToLocal(place.area.localToGlobal(place.corner));
    final ratio = MediaQuery.devicePixelRatioOf(context);
    unawaited(
      _map?.logo.changePosition(
        const kakao.MapGravity(
          kakao.HorizontalAlign.left,
          kakao.VerticalAlign.bottom,
        ),
        local.dx * ratio,
        (box.size.height - local.dy) * ratio,
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ColoredBox(
    color: AppColors.mapPlaceholder,
    child: Padding(
      padding: EdgeInsets.only(
        bottom: _shrink / MediaQuery.devicePixelRatioOf(context),
      ),
      child: LayoutBuilder(
        builder: (_, constraints) {
          final size = constraints.biggest;
          final camera = _camera =
              _camera?.withNonRotatedSize(size) ??
              widget.initialFit.fit(
                MapCamera(
                  crs: const Epsg3857(),
                  center: const LatLng(0, 0),
                  zoom: 0,
                  rotation: 0,
                  nonRotatedSize: size,
                ),
              );
          return _absent ? const SizedBox.expand() : _buildMap(camera);
        },
      ),
    ),
  );

  Widget _buildMap(MapCamera camera) => kakao.KakaoMap(
    key: ValueKey(_mapNumber),
    option: kakao.KakaoMapOption(
      position: toKakaoPoint(camera.center),
      zoomLevel: camera.zoom.round(),
    ),
    // forceHybridComposition 은 켜지 않는다. 지도가 없는 화면에서 앱을 떠났다 돌아오면 화면이 검게 남는다(실측).
    onMapReady: _onReady,
    onMapError: (error) {
      debugPrint('kakao map failed: $error');
      unawaited(_giveUp());
    },
    onCameraMoveStart: (gesture) {
      if (mounted && gesture != kakao.GestureType.unknown) {
        widget.onMovedByHand?.call();
      }
    },
    onCameraMoveEnd: (_, gesture) {
      if (!mounted) return;
      if (gesture != kakao.GestureType.unknown) unawaited(_rememberCamera());
      _onMoveEnd();
    },
  );
}
