import 'package:flutter/material.dart';

import '../theme/app_theme.dart';
import 'option_sheet.dart';
import 'plan_draft.dart';
import 'plan_request.dart';

/// 구간마다 수단을 고른다. 경유지가 없으면 구간은 하나다. 고르지 않고 닫으면 null.
Future<List<SegmentMode>?> showSegmentModeSheet(
  BuildContext context,
  PlanDraft draft,
) => showModalBottomSheet<List<SegmentMode>>(
  context: context,
  isScrollControlled: true,
  builder: (_) => _SegmentModeSheet(draft: draft),
);

class _SegmentModeSheet extends StatefulWidget {
  const _SegmentModeSheet({required this.draft});

  final PlanDraft draft;

  @override
  State<_SegmentModeSheet> createState() => _SegmentModeSheetState();
}

class _SegmentModeSheetState extends State<_SegmentModeSheet> {
  late final List<SegmentMode> _modes = List.of(widget.draft.modes);

  @override
  Widget build(BuildContext context) => OptionSheet(
    title: '이동 수단',
    onApply: () => Navigator.pop(context, _modes),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 14,
      children: [
        for (var i = 0; i < _modes.length; i++)
          Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            spacing: 6,
            children: [
              if (_modes.length > 1)
                Text(_describeSegment(i), style: AppTextStyles.small),
              _buildSelector(i),
            ],
          ),
      ],
    ),
  );

  Widget _buildSelector(int i) => SegmentedButton<SegmentMode>(
    segments: [
      for (final mode in SegmentMode.values)
        ButtonSegment(value: mode, label: Text(mode.label)),
    ],
    selected: {_modes[i]},
    showSelectedIcon: false,
    onSelectionChanged: (selection) =>
        setState(() => _modes[i] = selection.first),
  );

  /// "서울역 → 여의도역". 구간 i 의 양 끝.
  String _describeSegment(int i) {
    final draft = widget.draft;
    final names = [
      draft.origin?.name ?? '출발지',
      for (final via in draft.via) via.name,
      draft.destination?.name ?? '도착지',
    ];
    return '${names[i]} → ${names[i + 1]}';
  }
}
