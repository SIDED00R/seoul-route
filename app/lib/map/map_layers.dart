import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';

import '../theme/app_colors.dart';
import 'app_map_controller.dart';

/// VWorld 바탕 타일(서버 프록시). 미니 지도와, 카카오 지도를 쓸 수 없는 화면이 쓴다.
class BaseTileLayer extends StatelessWidget {
  const BaseTileLayer({
    super.key,
    required this.urlTemplate,
    required this.headers,
  });

  final String urlTemplate;
  final Map<String, String> headers;

  @override
  Widget build(BuildContext context) => TileLayer(
    urlTemplate: urlTemplate,
    tileProvider: NetworkTileProvider(headers: headers),
    userAgentPackageName: 'kr.seoulroute.seoul_route',
    // VWorld 는 256px 래스터라 560dpi 화면에서 흐리다. 템플릿에 {r} 이 없으면 flutter_map 이
    // 한 단계 높은 줌 타일을 받아 절반 크기로 그리는 시뮬레이션 모드로 동작한다(글자는 작아진다).
    retinaMode: true,
  );
}

/// 지도 자료 출처. 카카오 지도면 로고도 이 자리에 맞춰 시트에 가리지 않게 한다(카카오 지도는 로고를 가리면 안 된다).
class MapAttribution extends StatelessWidget {
  const MapAttribution({super.key, this.map, this.bottom = 0});

  static const _left = 6.0;
  static const _gap = 4.0; // 가리는 시트와의 사이

  /// 카카오 로고와 그 오른쪽 틈. 로고 너비는 화면 밀도에 따라 33~43 이다(실측).
  static const _logoWidth = 46.0;

  /// 출처를 밝힐 지도. null 이면 늘 VWorld 로 그리는 미니 지도다.
  final AppMapController? map;

  /// 지도 아래를 가리는 시트의 높이.
  final double bottom;

  @override
  Widget build(BuildContext context) {
    final map = this.map;
    if (map == null) return _buildForTiles();
    return ListenableBuilder(
      listenable: map,
      builder: (_, _) => map.usesKakao ? _buildForKakao(map) : _buildForTiles(),
    );
  }

  Widget _buildForTiles() =>
      _buildText('© VWorld(국토교통부), OSM, 서울시', left: _left);

  Widget _buildForKakao(AppMapController map) => LayoutBuilder(
    builder: (context, _) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        final area = context.mounted ? context.findRenderObject() : null;
        if (area is! RenderBox) return;
        map.placeLogo((
          area: area,
          corner: Offset(_left, area.size.height - bottom - _gap),
        ));
      });
      return _buildText('© OSM, 서울시', left: _left + _logoWidth);
    },
  );

  Widget _buildText(String text, {required double left}) => Align(
    alignment: Alignment.bottomLeft,
    child: Padding(
      padding: EdgeInsets.only(left: left, bottom: bottom + _gap),
      child: DecoratedBox(
        decoration: const BoxDecoration(color: AppColors.statusBarHaze),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
          child: Text(
            text,
            textScaler: TextScaler.noScaling,
            style: const TextStyle(fontSize: 9, color: AppColors.secondaryText),
          ),
        ),
      ),
    ),
  );
}
