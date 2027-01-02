import 'package:flutter/material.dart';

import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'departure_alarm.dart';

/// 홈에 보이는 걸어 둔 나갈 시각 알림. 누르면 그 경로를 열고, 오른쪽 단추로 끈다. 걸어 둔 것이 없으면 그리지 않는다.
class DepartureAlarmCard extends StatelessWidget {
  const DepartureAlarmCard({super.key, required this.onOpen});

  final void Function(DepartureAlarm alarm) onOpen;

  @override
  Widget build(BuildContext context) => ValueListenableBuilder(
    valueListenable: DepartureAlarms.instance.current,
    builder: (_, alarm, _) =>
        alarm == null ? const SizedBox.shrink() : _buildTile(alarm),
  );

  Widget _buildTile(DepartureAlarm alarm) => InkWell(
    onTap: () => onOpen(alarm),
    child: Padding(
      padding: const EdgeInsets.fromLTRB(20, 4, 8, 4),
      child: Row(
        spacing: 11,
        children: [
          const Icon(AppIcons.clock, size: 19, color: AppColors.primary),
          Expanded(
            child: Text(
              '${alarm.itinerary.startClock}에 나가기, ${alarm.destinationName}',
              style: AppTextStyles.strong,
            ),
          ),
          IconButton(
            tooltip: '알림 끄기',
            onPressed: DepartureAlarms.instance.cancel,
            icon: const Icon(AppIcons.close, size: 19),
          ),
        ],
      ),
    ),
  );
}
