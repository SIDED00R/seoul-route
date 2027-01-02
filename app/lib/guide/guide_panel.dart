import 'package:flutter/material.dart';

import '../display_format.dart';
import '../geometry.dart';
import '../itinerary/itinerary.dart';
import '../itinerary/leg_bar.dart';
import '../itinerary/leg_endpoint_name.dart';
import '../map/map_overlays.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'guide_session.dart';
import 'sensing/activity_classifier.dart';

/// 안내 화면 아래 시트: 도착 시각과 남은 시간, 지금 구간, 다음 할 일, 구간 넘기기와 종료, 수집 상태.
class GuidePanel extends StatelessWidget {
  const GuidePanel({super.key, required this.session, required this.onEnd});

  final GuideSession session;
  final VoidCallback onEnd;

  @override
  Widget build(BuildContext context) => MapSheetSurface(
    child: SafeArea(
      top: false,
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(20, 14, 20, 10),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: 8,
          children: [
            _buildArrival(),
            _buildLeg(session.tracker.current),
            _buildNext(),
            ..._buildActions(),
            _buildButtons(),
            _buildStatus(),
          ],
        ),
      ),
    ),
  );

  Widget _buildArrival() {
    final arrival = session.arrival;
    return Wrap(
      alignment: WrapAlignment.spaceBetween,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        if (arrival != null)
          Text.rich(
            TextSpan(
              text: formatClock(arrival.toLocal()),
              style: AppTextStyles.hugeTime,
              children: const [
                TextSpan(text: ' 도착', style: AppTextStyles.strong),
              ],
            ),
          ),
        Text(
          '${session.remainMinutes}분 남음',
          style: AppTextStyles.strong.copyWith(fontSize: 16),
        ),
        if (session.canSearchAgain)
          TextButton.icon(
            onPressed: session.searchAgain,
            icon: const Icon(AppIcons.refresh, size: 18),
            label: const Text('다시 찾기'),
          ),
      ],
    );
  }

  /// 지금 구간의 양 끝과, 걷거나 타고 가는 구간이면 끝까지 남은 거리.
  Widget _buildLeg(Leg leg) {
    final here = session.here;
    final remainMeters = here == null || !leg.selfPowered
        ? null
        : measureDistanceMeters(
            here.latitude,
            here.longitude,
            leg.toLatitude,
            leg.toLongitude,
          );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: 3,
      children: [
        Wrap(
          spacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            LegTag(leg: leg),
            Text(_describeEnds(leg), style: AppTextStyles.strong),
          ],
        ),
        Text(
          [
            leg.minutesLabel,
            if (leg.transitLeg && !session.staying)
              if (session.waitingToBoard)
                leg.ridesRail ? '열차 기다리는 중' : '버스 기다리는 중'
              else
                '탑승 중',
            if (remainMeters != null) '끝까지 ${formatDistance(remainMeters)}',
            ?leg.bikesLabel,
          ].join(', '),
          style: AppTextStyles.small,
        ),
        if (leg.fastExitLabel != null)
          Text(leg.fastExitLabel!, style: AppTextStyles.small),
      ],
    );
  }

  String _describeEnds(Leg leg) {
    final request = session.request;
    final from = resolveLegEndpointName(
      request,
      leg.fromName,
      leg.fromLatitude,
      leg.fromLongitude,
    );
    final to = resolveLegEndpointName(
      request,
      leg.toName,
      leg.toLatitude,
      leg.toLongitude,
    );
    return '$from → $to';
  }

  Widget _buildNext() => Row(
    crossAxisAlignment: CrossAxisAlignment.start,
    spacing: 8,
    children: [
      const Text('다음', style: AppTextStyles.small),
      Expanded(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(session.instruction.next),
            // 기다리는 중에는 안내 띠에 있다.
            if (!session.waitingToBoard && session.nextArrivals.isNotEmpty)
              Text(session.nextArrivals, style: AppTextStyles.strong),
          ],
        ),
      ),
    ],
  );

  /// 체류 중이거나 따릉이를 타는 동안에만 나오는 버튼.
  List<Widget> _buildActions() => [
    if (session.staying)
      FilledButton.icon(
        onPressed: session.endStay,
        icon: const Icon(AppIcons.walk),
        label: const Text('지금 출발'),
      ),
    if (session.canReturnBike)
      OutlinedButton.icon(
        onPressed: session.returnBikeElsewhere,
        icon: const Icon(AppIcons.parking),
        label: const Text('다른 대여소에 반납'),
      ),
  ];

  Widget _buildButtons() {
    final tracker = session.tracker;
    final canMove = session.canChangeLeg;
    return Row(
      spacing: 8,
      children: [
        Expanded(
          flex: 2,
          child: _PanelButton(
            label: '이전 구간',
            onPressed: tracker.index > 0 && canMove
                ? session.goToPreviousLeg
                : null,
          ),
        ),
        Expanded(
          flex: 2,
          child: _PanelButton(
            label: '다음 구간',
            onPressed: !tracker.isLast && canMove ? session.goToNextLeg : null,
          ),
        ),
        Expanded(
          flex: 3,
          child: _PanelButton(
            label: '안내 종료',
            onPressed: session.ending ? null : onEnd,
            background: AppColors.endButton,
            foreground: AppColors.endButtonText,
          ),
        ),
      ],
    );
  }

  /// 활동이 구간과 다르다는 경고(있을 때)와 수집 상태.
  Widget _buildStatus() {
    final uploader = session.uploader;
    final accuracyMeters = session.accuracyMeters;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (session.activityMismatch)
          Text(
            '감지된 활동(${ActivityClassifier.describeActivity(session.activity)})이 이 구간과 다릅니다. '
            '구간을 넘기거나 안내를 종료하세요. 이 동안의 샘플은 속도 학습에서 뺍니다.',
            style: AppTextStyles.smallAlert,
          ),
        Text(session.status, style: AppTextStyles.small.copyWith(fontSize: 12)),
        Text(
          [
            '샘플 ${session.sampleCount}',
            if (session.activityOn)
              '활동 ${ActivityClassifier.describeActivity(session.activity)}',
            if (accuracyMeters != null) '정확도 ${accuracyMeters.round()}m',
            '업로드 ${uploader.uploadedCount}',
            '대기 ${uploader.pendingCount}',
            if (uploader.failureCount > 0) '실패 ${uploader.failureCount}',
          ].join(', '),
          style: AppTextStyles.small.copyWith(fontSize: 12),
        ),
      ],
    );
  }
}

class _PanelButton extends StatelessWidget {
  const _PanelButton({
    required this.label,
    required this.onPressed,
    this.background = AppColors.softButton,
    this.foreground = AppColors.softButtonText,
  });

  final String label;
  final VoidCallback? onPressed;
  final Color background;
  final Color foreground;

  @override
  Widget build(BuildContext context) => FilledButton(
    onPressed: onPressed,
    style: FilledButton.styleFrom(
      backgroundColor: background,
      foregroundColor: foreground,
      minimumSize: const Size.fromHeight(50),
      padding: EdgeInsets.zero,
    ),
    child: Text(label),
  );
}
