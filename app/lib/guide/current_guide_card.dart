import 'package:flutter/material.dart';

import '../route/clock.dart';
import '../route/leg_endpoint_name.dart';
import '../route/mode_icon.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'active_guide.dart';
import 'guide_screen.dart';
import 'guide_session.dart';

/// 홈의 현재 안내. 진행 중인 안내의 지금 할 일과 남은 시간을 보여 주고, 누르면 안내 화면으로 돌아간다.
/// 안내 중이 아니면 아무것도 그리지 않는다.
class CurrentGuideCard extends StatelessWidget {
  const CurrentGuideCard({super.key, required this.onEnded});

  /// 세션이 스스로 끝났을 때 홈에 알린다(뒤로가기 처리를 되돌리려고).
  final VoidCallback onEnded;

  @override
  Widget build(BuildContext context) => ValueListenableBuilder(
    valueListenable: ActiveGuide.instance.session,
    builder: (context, session, _) => session == null || session.ended
        ? const SizedBox.shrink()
        : _GuideSummary(session: session, onEnded: onEnded),
  );
}

class _GuideSummary extends StatefulWidget {
  const _GuideSummary({required this.session, required this.onEnded});

  final GuideSession session;
  final VoidCallback onEnded;

  @override
  State<_GuideSummary> createState() => _GuideSummaryState();
}

class _GuideSummaryState extends State<_GuideSummary> {
  @override
  void initState() {
    super.initState();
    widget.session.addListener(_handleSessionChanged);
  }

  /// 안내를 갈아타면 이 상태는 그대로 남고 새 세션만 전달된다. 구독을 옮긴다.
  @override
  void didUpdateWidget(_GuideSummary old) {
    super.didUpdateWidget(old);
    if (identical(old.session, widget.session)) return;
    old.session.removeListener(_handleSessionChanged);
    widget.session.addListener(_handleSessionChanged);
  }

  @override
  void dispose() {
    widget.session.removeListener(_handleSessionChanged);
    super.dispose();
  }

  void _handleSessionChanged() {
    if (!mounted) return;
    setState(() {});
    if (widget.session.ended) widget.onEnded();
  }

  void _openGuide() => Navigator.push<void>(
    context,
    MaterialPageRoute(builder: (_) => GuideScreen.resume(widget.session)),
  );

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(16, 6, 16, 10),
    child: Material(
      color: AppColors.primary,
      borderRadius: BorderRadius.circular(14),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: _openGuide,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 10, 13),
          child: Row(
            children: [
              Expanded(child: _buildSummary()),
              const Icon(AppIcons.chevronRight, color: AppColors.onPrimary),
            ],
          ),
        ),
      ),
    ),
  );

  Widget _buildSummary() {
    final session = widget.session;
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
