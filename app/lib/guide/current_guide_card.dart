import 'package:flutter/material.dart';

import '../display_format.dart';
import '../itinerary/leg_endpoint_name.dart';
import '../itinerary/leg_style.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'active_guide.dart';
import 'guide_screen.dart';
import 'guide_session.dart';

/// 홈의 현재 안내. 진행 중인 안내의 지금 할 일과 남은 시간을 보여 주고, 누르면 안내 화면으로 돌아간다.
/// 안내 중이 아니면 아무것도 그리지 않는다.
class CurrentGuideCard extends StatelessWidget {
  const CurrentGuideCard({super.key});

  @override
  Widget build(BuildContext context) => RunningGuideBuilder(
    builder: (context, session, _) => session == null
        ? const SizedBox.shrink()
        : _buildCard(context, session),
  );

  void _openGuide(BuildContext context, GuideSession session) =>
      Navigator.push<void>(
        context,
        MaterialPageRoute(builder: (_) => GuideScreen.resume(session)),
      );

  Widget _buildCard(BuildContext context, GuideSession session) => Padding(
    padding: const EdgeInsets.fromLTRB(16, 6, 16, 10),
    child: Material(
      color: AppColors.primary,
      borderRadius: BorderRadius.circular(14),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: () => _openGuide(context, session),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 10, 13),
          child: Row(
            children: [
              Expanded(child: _buildSummary(session)),
              const Icon(AppIcons.chevronRight, color: AppColors.onPrimary),
            ],
          ),
        ),
      ),
    ),
  );

  Widget _buildSummary(GuideSession session) {
    final arrival = session.arrival;
    return DefaultTextStyle.merge(
      style: const TextStyle(color: AppColors.onPrimary, fontSize: 13.5),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        spacing: 3,
        children: [
          _buildRoute(session),
          Text(
            session.instruction.headline,
            style: AppTextStyles.sectionTitle.copyWith(
              color: AppColors.onPrimary,
            ),
          ),
          if (session.instruction.nextArrivals.isNotEmpty)
            Text(session.instruction.nextArrivals),
          Text(
            [
              if (arrival != null) '${formatClock(arrival.toLocal())} 도착',
              '${session.remainMinutes}분 남음',
            ].join(', '),
          ),
        ],
      ),
    );
  }

  Widget _buildRoute(GuideSession session) => Row(
    spacing: 5,
    children: [
      Icon(
        resolveModeIcon(session.tracker.current),
        size: 16,
        color: AppColors.onPrimary,
      ),
      Expanded(
        child: Text(
          _describeRoute(session),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
        ),
      ),
    ],
  );

  String _describeRoute(GuideSession session) {
    final first = session.itinerary.legs.first;
    final last = session.itinerary.legs.last;
    final origin = resolveLegEndpointName(
      session.request,
      first.fromName,
      first.fromLatitude,
      first.fromLongitude,
    );
    final destination = resolveLegEndpointName(
      session.request,
      last.toName,
      last.toLatitude,
      last.toLongitude,
    );
    return '$origin → $destination';
  }
}
