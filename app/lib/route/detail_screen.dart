import 'package:flutter/material.dart';
import 'package:flutter_map/flutter_map.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import '../guide/active_guide.dart';
import '../guide/guide_screen.dart';
import '../guide/replace_guide_confirm.dart';
import 'itinerary.dart';
import 'leg_endpoint_name.dart';
import 'mode_icon.dart';
import 'plan_request.dart';
import 'polyline.dart';

/// 경로 상세: VWorld 타일(서버 프록시) 위에 leg 폴리라인·출발/경유/도착 마커, 아래에 leg 목록.
class DetailScreen extends StatelessWidget {
  const DetailScreen({
    super.key,
    required this.api,
    required this.request,
    required this.itinerary,
    required this.index,
  });

  final ApiClient api;
  final PlanRequest request;
  final Itinerary itinerary;
  final int index;

  /// 안내를 시작한다. 다른 여정으로 이미 안내 중이면 물어보고, 그 안내를 끝낸 뒤에 시작한다 —
  /// 안내는 한 번에 하나뿐이다(위치 스트림·알림창이 하나). 끝내지 못했으면 한 번 더 묻는다.
  /// 기다리는 동안 다른 안내가 걸렸으면 시작하지 않는다.
  Future<void> _startGuide(BuildContext context) async {
    final running = ActiveGuide.instance.current;
    if (running != null &&
        !running.ended &&
        !identical(running.itinerary, itinerary)) {
      if (!await confirmReplaceGuide(context)) return;
      // end() 가 null 이면 못 보낸 샘플이 남았거나 trip 을 닫지 못한 것이다. 사용자에게 사유를 보이고 버릴지 묻는다.
      if (await running.end() == null) {
        if (!context.mounted ||
            !await confirmDiscardGuide(context, running.status)) {
          return;
        }
      }
      final current = ActiveGuide.instance.current;
      if (identical(current, running)) {
        ActiveGuide.instance.clear();
      } else if (current != null && !current.ended) {
        return;
      }
    }
    if (!context.mounted) return;
    await Navigator.push(
      context,
      MaterialPageRoute(
        builder: (_) =>
            GuideScreen(api: api, request: request, itinerary: itinerary),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(
          '후보 $index · ${itinerary.minutes}분'
          '${itinerary.realtimeLabel == null ? '' : ' · ${itinerary.realtimeLabel}'}',
        ),
      ),
      floatingActionButton: FloatingActionButton.extended(
        onPressed: () => _startGuide(context),
        icon: const Icon(Icons.navigation),
        label: const Text('안내 시작'),
      ),
      body: Column(
        children: [
          Expanded(flex: 3, child: _buildMap()),
          Expanded(flex: 2, child: _buildLegList()),
        ],
      ),
    );
  }

  /// 구간의 경로선. 서버가 선을 주지 않은 구간은 양 끝을 잇는다.
  List<LatLng> _resolvePoints(Leg leg) => leg.polyline.isEmpty
      ? [
          LatLng(leg.fromLatitude, leg.fromLongitude),
          LatLng(leg.toLatitude, leg.toLongitude),
        ]
      : decodePolyline(leg.polyline);

  Polyline _buildPolyline(Leg leg, List<LatLng> points) => Polyline(
    points: points,
    color: resolveModeColor(leg),
    strokeWidth: leg.mode == 'WALK' ? 4 : 6,
    pattern: leg.mode == 'WALK'
        ? const StrokePattern.dotted()
        : const StrokePattern.solid(),
  );

  /// 도보로 건너는 횡단보도.
  List<Marker> _buildCrosswalkMarkers() => [
    for (final leg in itinerary.legs)
      for (final step in leg.steps)
        if (step.crosswalk)
          _buildMarker(
            LatLng(step.latitude, step.longitude),
            Icons.directions_walk,
            Colors.orange.shade800,
            size: 16,
          ),
  ];

  /// 출발지·경유지·도착지와 따릉이 대여·반납 대여소.
  List<Marker> _buildMarkers() {
    return [
      _buildMarker(
        LatLng(request.origin.latitude, request.origin.longitude),
        Icons.trip_origin,
        Colors.green,
      ),
      for (final via in request.via)
        _buildMarker(
          LatLng(via.latitude, via.longitude),
          Icons.flag,
          Colors.orange,
        ),
      _buildMarker(
        LatLng(request.destination.latitude, request.destination.longitude),
        Icons.place,
        Colors.red,
      ),
      for (final leg in itinerary.legs)
        if (leg.rentedBike) ...[
          _buildMarker(
            LatLng(leg.fromLatitude, leg.fromLongitude),
            Icons.pedal_bike,
            Colors.green.shade900,
          ),
          _buildMarker(
            LatLng(leg.toLatitude, leg.toLongitude),
            Icons.local_parking,
            Colors.green.shade900,
          ),
        ],
    ];
  }

  Widget _buildMap() {
    final legPoints = [for (final leg in itinerary.legs) _resolvePoints(leg)];
    final all = legPoints.expand((points) => points).toList();
    if (all.isEmpty) {
      all.addAll([
        LatLng(request.origin.latitude, request.origin.longitude),
        LatLng(request.destination.latitude, request.destination.longitude),
      ]);
    }
    final polylines = [
      for (var i = 0; i < legPoints.length; i++)
        _buildPolyline(itinerary.legs[i], legPoints[i]),
    ];
    return FlutterMap(
      options: MapOptions(
        initialCameraFit: CameraFit.bounds(
          bounds: LatLngBounds.fromPoints(all),
          padding: const EdgeInsets.all(32),
        ),
      ),
      children: [
        TileLayer(
          urlTemplate: api.tileUrlTemplate,
          tileProvider: NetworkTileProvider(headers: api.tileHeaders),
          userAgentPackageName: 'kr.seoulroute.seoul_route',
          // VWorld 는 256px 래스터라 560dpi 화면에서 흐리다. 템플릿에 {r} 이 없으면 flutter_map 이
          // 한 단계 높은 줌 타일을 받아 절반 크기로 그리는 시뮬레이션 모드로 동작한다(글자는 작아진다).
          retinaMode: true,
        ),
        PolylineLayer(polylines: polylines),
        MarkerLayer(markers: [..._buildCrosswalkMarkers(), ..._buildMarkers()]),
        const RichAttributionWidget(
          attributions: [
            TextSourceAttribution('© VWorld(국토교통부) · OSM · 서울시 따릉이'),
          ],
        ),
      ],
    );
  }

  Widget _buildLegList() {
    return ListView.builder(
      // 마지막 구간 줄이 "안내 시작" 버튼에 가리지 않게
      padding: const EdgeInsets.only(bottom: 88),
      itemCount: itinerary.legs.length,
      itemBuilder: (context, i) => _buildLegTile(itinerary.legs[i]),
    );
  }

  Widget _buildLegTile(Leg leg) {
    final notes = _buildLegNotes(leg);
    return ListTile(
      dense: true,
      leading: Icon(resolveModeIcon(leg), color: resolveModeColor(leg)),
      title: Text(
        '${leg.label} · ${(leg.durationSeconds / 60).round()}분'
        '${leg.selfPowered ? ' · ${(leg.distanceMeters / 1000).toStringAsFixed(1)}km' : ''}',
      ),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '${_resolveName(leg.fromName, leg.fromLatitude, leg.fromLongitude)} ${leg.startClock} → '
            '${_resolveName(leg.toName, leg.toLatitude, leg.toLongitude)} ${leg.endClock}',
          ),
          ...notes,
        ],
      ),
      isThreeLine: notes.isNotEmpty,
    );
  }

  /// 구간 아래에 덧붙는 줄. 해당하는 정보가 있는 것만 나온다.
  List<Widget> _buildLegNotes(Leg leg) {
    return [
      // 대중교통: 방면·정거장 수
      if (leg.rideLabel != null) Text(leg.rideLabel!),
      // 따릉이: 빌릴 대여소에 남아 있는 자전거
      if (leg.bikesLabel != null)
        Text(leg.bikesLabel!, style: TextStyle(color: Colors.green.shade800)),
      // 앞뒤 차·배차: 실시간 다음 차 / 시간표 앞·뒤 열차 / 배차간격
      if (leg.scheduleLabel != null)
        Text(leg.scheduleLabel!, style: TextStyle(color: Colors.teal.shade700)),
      // 지하철: 하차역에서 계단·에스컬레이터·엘리베이터가 있는 칸-문
      if (leg.fastExitLabel != null)
        Text(
          leg.fastExitLabel!,
          style: TextStyle(color: Colors.indigo.shade700),
        ),
      // 도보·따릉이: 건너는 횡단보도와 그 신호 대기(소요에 포함)
      if (leg.crossingLabel != null)
        Text(
          leg.crossingLabel!,
          style: TextStyle(color: Colors.orange.shade800),
        ),
    ];
  }

  String _resolveName(String name, double latitude, double longitude) =>
      resolveLegEndpointName(request, name, latitude, longitude);

  Marker _buildMarker(
    LatLng point,
    IconData icon,
    Color color, {
    double size = 28,
  }) => Marker(
    point: point,
    width: size + 4,
    height: size + 4,
    child: Icon(icon, color: color, size: size),
  );
}
