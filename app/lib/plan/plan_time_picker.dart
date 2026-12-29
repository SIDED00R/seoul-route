import 'package:flutter/material.dart';

import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'option_sheet.dart';
import 'plan_time.dart';

/// 출발·도착 시각을 아래 시트에서 고른다. 고르지 않고 닫으면 null. arriveEnabled 가 false 면 도착 시각을 고를 수 없다.
Future<PlanTime?> showPlanTimeSheet(
  BuildContext context, {
  required PlanTime initial,
  required bool arriveEnabled,
  required DateTime Function() now,
}) {
  var time = initial;
  return showModalBottomSheet<PlanTime>(
    context: context,
    builder: (context) => StatefulBuilder(
      builder: (context, setState) => OptionSheet(
        title: '출발·도착 시각',
        onApply: () => Navigator.pop(context, time),
        child: _PlanTimePicker(
          value: time,
          arriveEnabled: arriveEnabled,
          onChanged: (value) => setState(() => time = value),
          now: now,
        ),
      ),
    ),
  );
}

/// 출발·도착 시각을 고르면 기본값(출발 = 5분 뒤, 도착 = 1시간 뒤, 5분 단위 올림)이 들어가고, 시각 버튼을 누르면
/// 날짜(오늘부터 30일)와 시각을 묻는다.
class _PlanTimePicker extends StatelessWidget {
  const _PlanTimePicker({
    required this.value,
    required this.onChanged,
    required this.arriveEnabled,
    required this.now,
  });

  final PlanTime value;
  final ValueChanged<PlanTime> onChanged;
  final bool arriveEnabled;
  final DateTime Function() now;

  DateTime _computeDefaultTime(PlanTimeKind kind) {
    // 지금에서 바로 올리면 고르는 사이에 지난 시각이 될 수 있어 출발도 5분을 둔다.
    final time = now().add(
      kind == PlanTimeKind.arrive
          ? const Duration(hours: 1)
          : const Duration(minutes: 5),
    );
    // 초 이하가 남아 있으면 다음 분부터 5분 단위로 올린다(10:05:30 → 10:10, 10:05:00 → 10:05).
    final whole =
        time.second == 0 && time.millisecond == 0 && time.microsecond == 0;
    return DateTime(
      time.year,
      time.month,
      time.day,
      time.hour,
      ((time.minute + (whole ? 0 : 1)) / 5).ceil() * 5,
    );
  }

  Future<void> _pickAt(BuildContext context) async {
    final base = value.at ?? _computeDefaultTime(value.kind);
    final today = now();
    final first = DateTime(today.year, today.month, today.day);
    final day = await showDatePicker(
      context: context,
      initialDate: base.isBefore(first) ? first : base,
      firstDate: first,
      lastDate: first.add(const Duration(days: 30)),
    );
    if (day == null || !context.mounted) return;
    final timeOfDay = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(base),
    );
    if (timeOfDay == null) return;
    onChanged(
      PlanTime(
        value.kind,
        DateTime(
          day.year,
          day.month,
          day.day,
          timeOfDay.hour,
          timeOfDay.minute,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    spacing: 8,
    children: [
      _buildKindSelector(),
      if (value.kind != PlanTimeKind.now)
        OutlinedButton.icon(
          onPressed: () => _pickAt(context),
          icon: const Icon(AppIcons.clock),
          label: Text(value.formatLabel(now())),
        ),
      if (!arriveEnabled)
        const Text(
          '경유지가 있거나 구간 수단을 고정하면 도착 시각은 고를 수 없습니다',
          style: AppTextStyles.small,
        ),
    ],
  );

  Widget _buildKindSelector() {
    return SegmentedButton<PlanTimeKind>(
      segments: [
        for (final kind in PlanTimeKind.values)
          ButtonSegment(
            value: kind,
            label: Text(kind.label),
            enabled: kind != PlanTimeKind.arrive || arriveEnabled,
          ),
      ],
      selected: {value.kind},
      showSelectedIcon: false,
      onSelectionChanged: (selected) => onChanged(
        selected.first == PlanTimeKind.now
            ? PlanTime.now
            : PlanTime(selected.first, _computeDefaultTime(selected.first)),
      ),
    );
  }
}
