import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';

import '../api_client.dart';
import 'app_map_controller.dart';
import 'kakao_map_view.dart';
import 'tile_map_view.dart';

/// 홈, 경로, 안내 화면의 지도. 카카오 지도로 그리고, 쓸 수 없으면 VWorld 타일로 그린다. 선과 표시의 자료형은 두 지도가
/// 같이 쓰도록 flutter_map 의 것을 쓴다.
class AppMap extends StatelessWidget {
  const AppMap({
    super.key,
    required this.api,
    required this.controller,
    required this.initialFit,
    this.lines = const [],
    this.marks = const [],
    this.closeUpMarks = const [],
    this.onMovedByHand,
  });

  /// VWorld 타일을 받을 서버. null 이면 타일 없이 바탕색만 보인다.
  final ApiClient? api;
  final AppMapController controller;

  /// 처음 비출 자리.
  final CameraFit initialFit;

  /// 뒤에 있는 선이 위에 그려진다.
  final List<Polyline> lines;

  /// 뒤에 있는 표시가 위에 그려진다.
  final List<Marker> marks;

  /// 가까이 볼 때만 보이는 표시. marks 아래에 그린다.
  final List<Marker> closeUpMarks;
  final VoidCallback? onMovedByHand;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: controller,
    builder: (_, _) => controller.usesKakao
        ? KakaoMapView(
            controller: controller,
            initialFit: initialFit,
            lines: lines,
            marks: marks,
            closeUpMarks: closeUpMarks,
            onMovedByHand: onMovedByHand,
          )
        : TileMapView(
            api: api,
            controller: controller,
            initialFit: initialFit,
            lines: lines,
            marks: marks,
            closeUpMarks: closeUpMarks,
            onMovedByHand: onMovedByHand,
          ),
  );
}
