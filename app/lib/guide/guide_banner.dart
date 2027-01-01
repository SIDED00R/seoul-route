import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../itinerary/itinerary.dart';
import '../itinerary/leg_style.dart';
import '../theme/app_colors.dart';
import '../theme/app_theme.dart';
import 'instruction/instruction.dart';

/// 안내 화면 맨 위 띠: 지금 구간과 지금 할 일.
class GuideBanner extends StatelessWidget {
  const GuideBanner({
    super.key,
    required this.leg,
    required this.legNumber,
    required this.legCount,
    required this.instruction,
  });

  final Leg leg;
  final int legNumber; // 1부터
  final int legCount;
  final Instruction instruction;

  @override
  Widget build(BuildContext context) => AnnotatedRegion(
    value: SystemUiOverlayStyle.light,
    child: Material(
      color: AppColors.primary,
      borderRadius: const BorderRadius.vertical(bottom: Radius.circular(18)),
      child: SafeArea(
        bottom: false,
        child: DefaultTextStyle.merge(
          style: const TextStyle(
            color: AppColors.onPrimary,
            fontSize: 14.5,
            fontWeight: FontWeight.w600,
          ),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(4, 0, 18, 16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [_buildLegRow(), _buildInstruction()],
            ),
          ),
        ),
      ),
    ),
  );

  Widget _buildLegRow() => Row(
    children: [
      const BackButton(color: AppColors.onPrimary),
      Icon(resolveModeIcon(leg), size: 19, color: AppColors.onPrimary),
      const SizedBox(width: 6),
      Expanded(
        child: Text(leg.label, maxLines: 1, overflow: TextOverflow.ellipsis),
      ),
      Text('구간 $legNumber/$legCount'),
    ],
  );

  Widget _buildInstruction() => Padding(
    padding: const EdgeInsets.only(left: 14),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: 3,
      children: [
        Text(
          instruction.headline,
          style: AppTextStyles.headline.copyWith(color: AppColors.onPrimary),
        ),
        if (instruction.nextArrivals.isNotEmpty)
          Text(
            instruction.nextArrivals,
            style: AppTextStyles.sectionTitle.copyWith(
              color: AppColors.onPrimary,
            ),
          ),
        for (final detail in instruction.details) Text(detail),
      ],
    ),
  );
}
