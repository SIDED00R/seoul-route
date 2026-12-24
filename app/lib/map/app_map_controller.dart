import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../build_environment.dart';

/// 지금 카메라를 받아 옮길 카메라를 낸다.
typedef CameraMove = MapCamera Function(MapCamera current);

/// 지도 회사 로고의 왼쪽 아래 모서리를 둘 자리. corner 는 area 안의 좌표다. 화면이 넘어가는 동안에는 화면 좌표가 계속
/// 바뀌므로 화면 좌표로 바꾸지 않고 둔다.
typedef LogoPlace = ({RenderBox area, Offset corner});

/// 지도를 실제로 그리는 쪽(카카오 지도, VWorld 타일)이 따르는 조작.
abstract interface class MapEngine {
  void moveCamera(CameraMove move);

  void placeLogo(LogoPlace place);
}

/// 화면이 지도를 옮기는 창구. 지도가 준비되기 전에 옮기면 마지막 것을 기억했다가 준비됐을 때 옮긴다.
class AppMapController extends ChangeNotifier {
  MapEngine? _engine;
  CameraMove? _lastMove;
  bool _lastMoveDone = false; // _lastMove 를 지금 지도가 따랐는지
  LogoPlace? _logoPlace;
  bool _usesKakao = BuildEnvironment.kakaoNativeAppKey.isNotEmpty;

  /// 카카오 지도로 그리는지. 아니면 VWorld 타일로 그린다.
  bool get usesKakao => _usesKakao;

  /// 카카오 지도 SDK 가 오류를 알리면(인증 거절 등) 이 지도를 VWorld 타일로 바꾼다.
  void giveUpKakao() {
    _usesKakao = false;
    _engine = null; // VWorld 지도가 붙기 전에 온 이동을 곧 사라질 지도에 보내지 않는다
    _lastMoveDone = false;
    notifyListeners();
  }

  void attach(MapEngine engine) {
    _engine = engine;
    _applyLastMove();
    final logoPlace = _logoPlace;
    if (logoPlace != null) engine.placeLogo(logoPlace);
  }

  void detach(MapEngine engine) {
    if (identical(_engine, engine)) _engine = null;
  }

  /// point 를 지도 가운데에서 offset 만큼 떨어진 자리에 둔다. zoom 을 주지 않으면 지금 배율을 쓰되 minimumZoom
  /// 밑으로는 줄이지 않는다.
  void moveTo(
    LatLng point, {
    double? zoom,
    double minimumZoom = 0,
    Offset offset = Offset.zero,
  }) => _move((current) {
    final nextZoom = zoom ?? math.max(current.zoom, minimumZoom);
    final target = current.projectAtZoom(point, nextZoom);
    final center = current.rotatePoint(target, target - offset);
    return current.withPosition(
      center: current.unprojectAtZoom(center, nextZoom),
      zoom: nextZoom,
    );
  });

  void fit(CameraFit fit) => _move(fit.fit);

  void _move(CameraMove move) {
    _lastMove = move;
    _lastMoveDone = false;
    _applyLastMove();
  }

  void _applyLastMove() {
    final engine = _engine;
    final move = _lastMove;
    if (engine == null || move == null || _lastMoveDone) return;
    _lastMoveDone = true;
    engine.moveCamera(move);
  }

  void placeLogo(LogoPlace place) {
    _logoPlace = place;
    _engine?.placeLogo(place);
  }
}
