import 'package:flutter/material.dart';

import '../format/clock.dart';

/// 안내 화면 맨 위 카드: 도착 예정과 남은 시간, 지금 할 일, 다음 할 일.
class GuideCard extends StatelessWidget {
  const GuideCard({
    super.key,
    required this.icon,
    required this.color,
    required this.arrival,
    required this.remainMinutes,
    required this.now,
    required this.next,
  });

  final IconData icon;
  final Color color;
  final DateTime? arrival; // 도착 예정 시각(밀린 시간 반영). 없으면 남은 시간만 보여 준다
  final int remainMinutes;
  final String now;
  final String next;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final at = arrival;
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 8, 12, 4),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Icon(icon, color: color, size: 32),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '${at == null ? '' : '도착 예정 ${formatClock(at.toLocal())} · '}남은 $remainMinutes분',
                    style: theme.textTheme.bodySmall,
                  ),
                  const SizedBox(height: 2),
                  Text(
                    now,
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.bold,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text('다음: $next', style: theme.textTheme.bodySmall),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}
