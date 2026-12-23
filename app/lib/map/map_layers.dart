import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';

import '../theme/app_colors.dart';

/// 모든 지도의 바탕 타일(VWorld, 서버 프록시).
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

/// 지도 자료 출처. bottom 은 지도 아래를 가리는 시트의 높이다.
class MapAttribution extends StatelessWidget {
  const MapAttribution({super.key, this.bottom = 0});

  final double bottom;

  @override
  Widget build(BuildContext context) => Align(
    alignment: Alignment.bottomLeft,
    child: Padding(
      padding: EdgeInsets.only(left: 6, bottom: bottom + 4),
      child: const DecoratedBox(
        decoration: BoxDecoration(color: AppColors.statusBarHaze),
        child: Padding(
          padding: EdgeInsets.symmetric(horizontal: 4, vertical: 1),
          child: Text(
            '© VWorld(국토교통부), OSM, 서울시',
            textScaler: TextScaler.noScaling,
            style: TextStyle(fontSize: 9, color: AppColors.secondaryText),
          ),
        ),
      ),
    ),
  );
}
