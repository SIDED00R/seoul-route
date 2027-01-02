import 'package:flutter/material.dart';

import '../guide/status_notification.dart';
import '../itinerary/itinerary.dart';
import '../plan/plan_request.dart';
import '../theme/app_icons.dart';
import 'departure_alarm.dart';

/// 경로 상세에서 나갈 시각 알림을 걸고 끄는 단추. 알릴 시각이 이미 지난 경로에는 그리지 않는다.
class DepartureAlarmButton extends StatelessWidget {
  const DepartureAlarmButton({
    super.key,
    required this.request,
    required this.itinerary,
  });

  final PlanRequest request;
  final Itinerary itinerary;

  Future<void> _set(BuildContext context, DepartureAlarm alarm) async {
    final messenger = ScaffoldMessenger.of(context);
    final allowed = await requestNotificationPermission();
    // 화면을 열어 둔 사이 알릴 시각이 지났을 수 있다. 지난 시각으로 걸면 바로 울린다.
    final canRing = alarm.canRing(DateTime.now());
    if (allowed && canRing) await DepartureAlarms.instance.set(alarm);
    messenger.showSnackBar(
      SnackBar(
        content: Text(
          !allowed
              ? '폰 설정에서 이 앱의 알림을 켜야 알릴 수 있습니다'
              : canRing
              ? '${itinerary.startClock} 출발 ${DepartureAlarm.leadMinutes}분 전에 알립니다'
              : '알릴 시각이 지났습니다',
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ValueListenableBuilder(
    valueListenable: DepartureAlarms.instance.current,
    builder: (context, current, _) {
      final alarm = DepartureAlarm.create(request, itinerary);
      if (alarm == null || !alarm.canRing(DateTime.now())) {
        return const SizedBox.shrink();
      }
      final isSet = identical(current?.itinerary, itinerary);
      return Padding(
        padding: const EdgeInsets.only(right: 8),
        child: OutlinedButton.icon(
          style: OutlinedButton.styleFrom(minimumSize: const Size(0, 52)),
          onPressed: isSet
              ? DepartureAlarms.instance.cancel
              : () => _set(context, alarm),
          icon: const Icon(AppIcons.clock),
          label: Text(isSet ? '알림 끄기' : '출발 알림'),
        ),
      );
    },
  );
}
