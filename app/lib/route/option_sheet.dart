import 'package:flutter/material.dart';

import '../map/map_overlays.dart';
import '../theme/app_theme.dart';

/// 검색 조건 하나를 고르는 아래 시트의 틀. "적용" 을 눌러야 값이 돌아간다.
class OptionSheet extends StatelessWidget {
  const OptionSheet({
    super.key,
    required this.title,
    required this.onApply,
    required this.child,
  });

  final String title;
  final VoidCallback onApply;
  final Widget child;

  @override
  Widget build(BuildContext context) => SafeArea(
    child: SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          const SheetGrip(),
          Text(title, style: AppTextStyles.sectionTitle),
          const SizedBox(height: 14),
          child,
          const SizedBox(height: 18),
          FilledButton(
            style: wideButtonStyle,
            onPressed: onApply,
            child: const Text('적용'),
          ),
        ],
      ),
    ),
  );
}
