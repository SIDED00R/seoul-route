import 'package:flutter/material.dart';

import '../theme/app_theme.dart';

/// "환승 1회, 걷기 483m, 횡단보도 대기 2분 포함"처럼 쉼표로 잇는 작은 글. 자리가 모자라면 항목 사이에서만 줄을 바꾼다.
class ItineraryFacts extends StatelessWidget {
  const ItineraryFacts({super.key, required this.facts});

  final List<String> facts;

  @override
  Widget build(BuildContext context) => Wrap(
    children: [
      for (final (i, fact) in facts.indexed)
        Text(
          i == facts.length - 1 ? fact : '$fact, ',
          style: AppTextStyles.small,
        ),
    ],
  );
}
