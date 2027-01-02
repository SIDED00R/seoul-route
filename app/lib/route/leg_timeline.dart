import 'package:flutter/material.dart';

import '../api_client.dart';
import '../display_format.dart';
import '../itinerary/itinerary.dart';
import '../itinerary/leg_bar.dart';
import '../itinerary/leg_endpoint_name.dart';
import '../itinerary/leg_style.dart';
import '../plan/plan_request.dart';
import '../theme/app_colors.dart';
import '../theme/app_theme.dart';
import 'live_arrivals.dart';

/// 여정의 구간을 시간 순서로 세운 목록. 구간마다 출발 지점과 시각, 그 구간에서 알아야 할 것을 적고 끝에 도착지를 둔다.
class LegTimeline extends StatelessWidget {
  const LegTimeline({
    super.key,
    required this.api,
    required this.request,
    required this.itinerary,
  });

  final ApiClient api;
  final PlanRequest request;
  final Itinerary itinerary;

  @override
  Widget build(BuildContext context) {
    final legs = itinerary.legs;
    if (legs.isEmpty) return const SizedBox.shrink();
    final last = legs.last;
    return Column(
      children: [
        for (var i = 0; i < legs.length; i++)
          _TimelineRow(
            // 첫 구간의 시각은 건물을 나온 뒤라, 언제 나서야 하는지 알 수 있게 여정의 출발 시각을 적는다.
            clock: i == 0 && request.originBuildingSeconds > 0
                ? itinerary.startClock
                : legs[i].startClock,
            name: _resolveName(
              legs[i].fromName,
              legs[i].fromLatitude,
              legs[i].fromLongitude,
            ),
            pointColor: i == 0 ? AppColors.origin : resolveModeColor(legs[i]),
            leg: legs[i],
            notes: _buildNotes(i),
          ),
        _TimelineRow(
          clock: itinerary.endClock,
          name: _resolveName(last.toName, last.toLatitude, last.toLongitude),
          pointColor: AppColors.destination,
          notes: _buildBuildingNote(
            '건물에 들어가는',
            request.destinationBuildingSeconds,
          ),
        ),
      ],
    );
  }

  /// "건물에서 나오는 시간 3분 포함" / "건물에 들어가는 시간 3분 포함". 1분이 안 되면 적지 않는다.
  List<Widget> _buildBuildingNote(String movement, int seconds) {
    final minutes = (seconds / 60).round();
    return [
      if (minutes > 0)
        Text('$movement 시간 $minutes분 포함', style: AppTextStyles.small),
    ];
  }

  String _resolveName(String name, double latitude, double longitude) =>
      resolveLegEndpointName(request, name, latitude, longitude);

  /// 구간 i 아래에 적는 줄. 해당하는 정보가 있는 것만 나온다.
  List<Widget> _buildNotes(int i) {
    final legs = itinerary.legs;
    final leg = legs[i];
    final stayMinutes = i == 0 ? 0 : (legs[i - 1].staySeconds / 60).round();
    return [
      if (stayMinutes > 0)
        Text('${formatStay(stayMinutes)} 머무른 뒤 출발', style: AppTextStyles.small),
      if (i == 0)
        ..._buildBuildingNote('건물에서 나오는', request.originBuildingSeconds),
      Text(_describeMove(i)),
      if (leg.realtimeArrivalsSeconds.isNotEmpty)
        LiveArrivals(api: api, leg: leg),
      for (final notice in leg.notices)
        Text(notice.label, style: AppTextStyles.smallAlert),
      for (final label in [
        leg.scheduleLabel,
        leg.fastExitLabel,
        leg.bikesLabel,
        leg.crossingLabel,
      ])
        if (label != null) Text(label, style: AppTextStyles.small),
    ];
  }

  /// "1번 승강장, 사당 방면, 7정거장 16분" / "걷기 113m 2분" / "갈아타러 걷기 113m 1분".
  String _describeMove(int i) {
    final legs = itinerary.legs;
    final leg = legs[i];
    final ride = leg.rideLabel;
    if (ride != null) {
      final platform = leg.platform.isEmpty ? '' : '${leg.platformLabel}, ';
      return '$platform$ride ${leg.minutesLabel}';
    }
    final distance = formatDistance(leg.distanceMeters);
    if (leg.mode != 'WALK') return '$distance ${leg.minutesLabel}';
    final isTransfer =
        i > 0 &&
        i + 1 < legs.length &&
        legs[i - 1].transitLeg &&
        legs[i + 1].transitLeg;
    return '${isTransfer ? '갈아타러 ' : ''}걷기 $distance ${leg.minutesLabel}';
  }
}

/// 시각, 노선 색 줄, 내용으로 된 한 줄. leg 가 없으면 도착지다.
class _TimelineRow extends StatelessWidget {
  const _TimelineRow({
    required this.clock,
    required this.name,
    required this.pointColor,
    this.leg,
    this.notes = const [],
  });

  final String clock;
  final String name;
  final Color pointColor;
  final Leg? leg;
  final List<Widget> notes;

  @override
  Widget build(BuildContext context) {
    final leg = this.leg;
    // 안드로이드 14부터는 큰 값일수록 덜 키우므로, 칸 너비가 아니라 글자 크기가 커진 비율로 칸을 넓힌다.
    final fontSize = AppTextStyles.small.fontSize!;
    final textScale =
        MediaQuery.textScalerOf(context).scale(fontSize) / fontSize;
    return IntrinsicHeight(
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SizedBox(
            width: 42 * textScale,
            child: Padding(
              padding: const EdgeInsets.only(top: 2),
              child: Text(clock, style: AppTextStyles.small),
            ),
          ),
          SizedBox(
            width: 20,
            child: CustomPaint(
              painter: _RailPainter(leg: leg, pointColor: pointColor),
            ),
          ),
          const SizedBox(width: 9),
          Expanded(child: _buildContent(leg)),
        ],
      ),
    );
  }

  Widget _buildContent(Leg? leg) => Padding(
    padding: EdgeInsets.only(bottom: leg == null ? 4 : 18),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: 2,
      children: [
        Wrap(
          spacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            Text(name, style: AppTextStyles.strong.copyWith(fontSize: 15.5)),
            if (leg != null && leg.mode != 'WALK') LegTag(leg: leg),
          ],
        ),
        ...notes,
      ],
    ),
  );
}

/// 지점의 동그라미와 다음 지점까지의 줄. 도보는 점선이고, 도착지는 동그라미만 그린다.
class _RailPainter extends CustomPainter {
  const _RailPainter({required this.leg, required this.pointColor});

  final Leg? leg;
  final Color pointColor;

  static const _centerY = 10.0; // 지점 이름 줄의 가운데
  static const _radius = 5.5;
  static const _dotGap = 8.0;

  @override
  void paint(Canvas canvas, Size size) {
    final leg = this.leg;
    final x = size.width / 2;
    final end = size.height + _centerY;
    if (leg != null && leg.mode == 'WALK') {
      final dot = Paint()..color = AppColors.grip;
      final last = end - _radius - _dotGap / 2;
      for (var y = _centerY + _radius + _dotGap; y < last; y += _dotGap) {
        canvas.drawCircle(Offset(x, y), 2, dot);
      }
    } else if (leg != null) {
      final line = Paint()
        ..color = resolveModeColor(leg)
        ..strokeWidth = 6;
      canvas.drawLine(Offset(x, _centerY), Offset(x, end), line);
    }
    final center = Offset(x, _centerY);
    canvas.drawCircle(center, _radius, Paint()..color = AppColors.surface);
    canvas.drawCircle(
      center,
      _radius,
      Paint()
        ..color = pointColor
        ..style = PaintingStyle.stroke
        ..strokeWidth = 3.5,
    );
  }

  @override
  bool shouldRepaint(_RailPainter old) =>
      !identical(old.leg, leg) || old.pointColor != pointColor;
}
