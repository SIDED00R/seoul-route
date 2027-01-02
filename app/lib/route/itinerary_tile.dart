import 'package:flutter/material.dart';

import '../itinerary/itinerary.dart';
import '../itinerary/leg_bar.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'itinerary_facts.dart';

/// 경로 목록의 한 줄: 고른 기준, 소요 시간, 출발과 도착, 환승과 걷기, 실시간 여부, 지하철 공지, 구간 막대.
/// 처음 누르면 고르고(위 지도에 그 경로가 나온다), 고른 줄을 누르면 상세를 연다.
class ItineraryTile extends StatelessWidget {
  const ItineraryTile({
    super.key,
    required this.itinerary,
    required this.selected,
    required this.onSelect,
    required this.onOpen,
  });

  final Itinerary itinerary;
  final bool selected;
  final VoidCallback onSelect;
  final VoidCallback onOpen;

  static const _markWidth = 4.0;

  @override
  Widget build(BuildContext context) => Material(
    color: selected ? AppColors.selected : AppColors.surface,
    child: InkWell(
      onTap: selected ? onOpen : onSelect,
      child: DecoratedBox(
        decoration: BoxDecoration(
          border: Border(
            top: const BorderSide(color: AppColors.divider),
            left: BorderSide(
              color: selected ? AppColors.primary : AppColors.surface,
              width: _markWidth,
            ),
          ),
        ),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(20, 12, 20, 13),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (itinerary.labels.isNotEmpty) _buildLabels(),
              _buildTimes(),
              const SizedBox(height: 1),
              _buildSummary(),
              if (itinerary.noticeLabel != null)
                Text(itinerary.noticeLabel!, style: AppTextStyles.smallAlert),
              const SizedBox(height: 9),
              LegBar(legs: itinerary.legs),
              if (selected) _buildOpenHint(),
            ],
          ),
        ),
      ),
    ),
  );

  Widget _buildLabels() => Text(
    itinerary.labels.map((label) => label.text).join(', '),
    style: AppTextStyles.smallPrimary,
  );

  Widget _buildTimes() => Row(
    crossAxisAlignment: CrossAxisAlignment.baseline,
    textBaseline: TextBaseline.alphabetic,
    children: [
      Text('${itinerary.minutes}분', style: AppTextStyles.bigTime),
      const Spacer(),
      if (itinerary.startClock.isNotEmpty)
        Text(
          '${itinerary.startClock} ~ ${itinerary.endClock}',
          style: AppTextStyles.strong.copyWith(fontSize: 14),
        ),
    ],
  );

  Widget _buildSummary() => Row(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Expanded(
        child: ItineraryFacts(
          facts: [
            itinerary.transferWalkLabel,
            ?itinerary.crossingLabel,
            ?itinerary.replannedLabel,
          ],
        ),
      ),
      const SizedBox(width: 10),
      if (itinerary.departLabel != null)
        Text(itinerary.departLabel!, style: AppTextStyles.small),
      if (itinerary.realtimeLabel != null) ...[
        const SizedBox(width: 6),
        Text(itinerary.realtimeLabel!, style: AppTextStyles.smallAlert),
      ],
    ],
  );

  Widget _buildOpenHint() => const Padding(
    padding: EdgeInsets.only(top: 9),
    child: Row(
      mainAxisAlignment: MainAxisAlignment.end,
      children: [
        Text(
          '자세히 보기',
          style: TextStyle(
            fontSize: 13.5,
            fontWeight: FontWeight.w700,
            color: AppColors.primary,
          ),
        ),
        Icon(AppIcons.chevronRight, size: 16, color: AppColors.primary),
      ],
    ),
  );
}
