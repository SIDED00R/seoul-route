import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../display_format.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';

/// 경유지에서 머무는 시간 선택. 자주 쓰는 값은 목록에서 한 번에 고르고, 그 밖의 값은 "직접 입력"으로 분 단위로 넣는다.
class ViaStayPicker extends StatelessWidget {
  const ViaStayPicker({
    super.key,
    required this.minutes,
    required this.onChanged,
  });

  final int minutes;
  final ValueChanged<int> onChanged;

  static const _presets = [0, 5, 10, 15, 20, 30, 45, 60, 90, 120];
  static const _maxMinutes = 180; // 서버 route 패키지의 체류 상한과 같다
  static const _custom = -1;

  @override
  Widget build(BuildContext context) {
    final values = {..._presets, minutes}.toList()..sort();
    return PopupMenuButton<int>(
      tooltip: '머무는 시간',
      initialValue: minutes,
      onSelected: (value) => _select(context, value),
      itemBuilder: (_) => [
        for (final optionMinutes in values)
          PopupMenuItem(
            value: optionMinutes,
            child: Text(formatStay(optionMinutes)),
          ),
        const PopupMenuItem(value: _custom, child: Text('직접 입력')),
      ],
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 10),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              minutes > 0 ? '${formatStay(minutes)} 머무름' : formatStay(0),
              style: AppTextStyles.small,
            ),
            const Icon(
              AppIcons.chevronDown,
              size: 15,
              color: AppColors.secondaryText,
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _select(BuildContext context, int value) async {
    if (value != _custom) return onChanged(value);
    final customMinutes = await _askStayMinutes(context, minutes);
    if (customMinutes != null) onChanged(customMinutes);
  }
}

/// 체류 분을 직접 입력받는다(1~_maxMinutes). 취소하면 null.
Future<int?> _askStayMinutes(BuildContext context, int initial) {
  final text = TextEditingController(text: initial > 0 ? '$initial' : '');
  return showDialog<int>(
    context: context,
    builder: (context) => StatefulBuilder(
      builder: (context, setState) {
        final value = int.tryParse(text.text);
        final valid =
            value != null && value >= 1 && value <= ViaStayPicker._maxMinutes;
        return AlertDialog(
          title: const Text('머무는 시간'),
          content: TextField(
            controller: text,
            autofocus: true,
            keyboardType: TextInputType.number,
            inputFormatters: [FilteringTextInputFormatter.digitsOnly],
            decoration: InputDecoration(
              suffixText: '분',
              helperText: '1~${ViaStayPicker._maxMinutes}분',
              errorText: text.text.isEmpty || valid
                  ? null
                  : '1~${ViaStayPicker._maxMinutes}분 사이로 넣어 주세요',
            ),
            onChanged: (_) => setState(() {}),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('취소'),
            ),
            FilledButton(
              onPressed: valid ? () => Navigator.pop(context, value) : null,
              child: const Text('확인'),
            ),
          ],
        );
      },
    ),
  );
}
