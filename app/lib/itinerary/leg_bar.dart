import 'dart:math';

import 'package:flutter/material.dart';

import '../theme/app_colors.dart';
import 'itinerary.dart';
import 'leg_style.dart';

/// 구간을 걸리는 시간만큼의 폭으로 이어 붙인 막대. 도보는 회색 칸에 분, 나머지는 노선 색에 노선 이름이다.
class LegBar extends StatelessWidget {
  const LegBar({super.key, required this.legs});

  final List<Leg> legs;

  /// 아주 짧은 구간도 칸이 보이도록 이 시간만큼의 폭은 준다.
  static const _minimumSeconds = 144.0;

  @override
  Widget build(BuildContext context) => ClipRRect(
    borderRadius: BorderRadius.circular(6),
    child: SizedBox(
      height: 22,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        spacing: 2,
        children: [
          for (final leg in legs)
            Expanded(
              flex: max(leg.durationSeconds, _minimumSeconds).round(),
              child: leg.mode == 'WALK' ? _buildWalk(leg) : _buildRide(leg),
            ),
        ],
      ),
    ),
  );

  Widget _buildWalk(Leg leg) {
    final minutes = (leg.durationSeconds / 60).round();
    return ColoredBox(
      color: AppColors.walkFill,
      child: LayoutBuilder(
        builder: (context, constraints) => Center(
          child: constraints.maxWidth < 16
              ? null
              : Text(
                  '$minutes',
                  textScaler: TextScaler.noScaling,
                  style: _buildLabelStyle(AppColors.walkText),
                ),
        ),
      ),
    );
  }

  Widget _buildRide(Leg leg) {
    final textColor = resolveLegTextColor(leg);
    return ColoredBox(
      color: resolveModeColor(leg),
      child: LayoutBuilder(
        builder: (context, constraints) => Row(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            if (constraints.maxWidth >= 16)
              Icon(resolveModeIcon(leg), size: 14, color: textColor),
            if (constraints.maxWidth >= 44)
              Flexible(
                child: Text(
                  ' ${leg.shortLabel}',
                  maxLines: 1,
                  overflow: TextOverflow.clip,
                  softWrap: false,
                  textScaler: TextScaler.noScaling,
                  style: _buildLabelStyle(textColor),
                ),
              ),
          ],
        ),
      ),
    );
  }

  static TextStyle _buildLabelStyle(Color color) =>
      TextStyle(fontSize: 12, fontWeight: FontWeight.w700, color: color);
}

/// 노선 이름표. 노선 색 바탕에 이름을 적는다.
class LegTag extends StatelessWidget {
  const LegTag({super.key, required this.leg});

  final Leg leg;

  @override
  Widget build(BuildContext context) => DecoratedBox(
    decoration: BoxDecoration(
      color: resolveModeColor(leg),
      borderRadius: BorderRadius.circular(6),
    ),
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
      child: Text(
        leg.label,
        style: TextStyle(
          fontSize: 12.5,
          fontWeight: FontWeight.w700,
          color: resolveLegTextColor(leg),
        ),
      ),
    ),
  );
}
