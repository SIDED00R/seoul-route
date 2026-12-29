import 'package:flutter/material.dart';

import '../place/place.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'plan_draft.dart';
import 'plan_request.dart';
import 'via_stay_picker.dart';

/// 경로 목록 위의 검색 조건: 출발·경유·도착 상자와 시각·수단·경유지 줄. 값은 바꾸지 않고 눌린 것만 알린다.
class PlanForm extends StatelessWidget {
  const PlanForm({
    super.key,
    required this.draft,
    required this.locating,
    required this.now,
    required this.onPickOrigin,
    required this.onLocateOrigin,
    required this.onPickDestination,
    required this.onSwap,
    required this.onRemoveVia,
    required this.onStayChanged,
    required this.onPickTime,
    required this.onPickModes,
    required this.onAddVia,
  });

  final PlanDraft draft;

  /// 출발지로 쓸 현재 위치를 받는 중이다.
  final bool locating;
  final DateTime Function() now;
  final VoidCallback onPickOrigin;
  final VoidCallback onLocateOrigin;
  final VoidCallback onPickDestination;
  final VoidCallback onSwap;
  final void Function(int via) onRemoveVia;
  final void Function(int via, int minutes) onStayChanged;
  final VoidCallback onPickTime;
  final VoidCallback onPickModes;
  final VoidCallback onAddVia;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(4, 8, 4, 2),
        child: Row(
          children: [
            const BackButton(color: AppColors.text),
            Expanded(child: _buildPlaces()),
            IconButton(
              tooltip: '출발·도착 바꾸기',
              onPressed: onSwap,
              icon: const Icon(AppIcons.swap, color: AppColors.text),
            ),
          ],
        ),
      ),
      _buildOptions(),
    ],
  );

  Widget _buildPlaces() => DecoratedBox(
    decoration: BoxDecoration(
      border: Border.all(color: AppColors.outline, width: 1.5),
      borderRadius: BorderRadius.circular(12),
    ),
    child: Column(
      children: [
        _PlaceRow(
          color: AppColors.origin,
          place: draft.origin,
          placeholder: locating ? '현재 위치 찾는 중' : '출발지 선택',
          onTap: onPickOrigin,
          trailing: IconButton(
            tooltip: '현재 위치',
            onPressed: locating ? null : onLocateOrigin,
            icon: const Icon(AppIcons.currentLocation, size: 19),
          ),
        ),
        for (var i = 0; i < draft.via.length; i++) ...[
          const Divider(),
          _buildVia(i),
        ],
        const Divider(),
        _PlaceRow(
          color: AppColors.destination,
          place: draft.destination,
          placeholder: '도착지 선택',
          onTap: onPickDestination,
        ),
      ],
    ),
  );

  Widget _buildVia(int i) => _PlaceRow(
    color: AppColors.via,
    place: draft.via[i],
    placeholder: '',
    trailing: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        // 글자를 아주 크게 쓰는 폰에서 체류 문구가 경유지 이름과 빼기 버튼을 밀어내지 않게 한다.
        MediaQuery.withClampedTextScaling(
          maxScaleFactor: 1.3,
          child: ViaStayPicker(
            minutes: draft.viaStayMinutes[i],
            onChanged: (minutes) => onStayChanged(i, minutes),
          ),
        ),
        IconButton(
          tooltip: '경유지 빼기',
          onPressed: () => onRemoveVia(i),
          icon: const Icon(AppIcons.close, size: 18),
        ),
      ],
    ),
  );

  Widget _buildOptions() => SingleChildScrollView(
    scrollDirection: Axis.horizontal,
    padding: const EdgeInsets.symmetric(horizontal: 10),
    child: Row(
      children: [
        _OptionButton(
          icon: AppIcons.clock,
          label: draft.time.formatLabel(now()),
          opensMenu: true,
          onPressed: onPickTime,
        ),
        _OptionButton(
          label: _describeModes(draft.modes),
          opensMenu: true,
          onPressed: onPickModes,
        ),
        if (draft.canAddVia)
          _OptionButton(icon: AppIcons.add, label: '경유지', onPressed: onAddVia),
      ],
    ),
  );

  static String _describeModes(List<SegmentMode> modes) {
    if (modes.every((mode) => mode == SegmentMode.any)) return '모든 수단';
    return modes.length == 1 ? modes.single.label : '구간마다 고른 수단';
  }
}

/// 상자 안의 한 줄. 이름이 길면 줄인다.
class _PlaceRow extends StatelessWidget {
  const _PlaceRow({
    required this.color,
    required this.place,
    required this.placeholder,
    this.onTap,
    this.trailing,
  });

  final Color color;
  final Place? place;
  final String placeholder;
  final VoidCallback? onTap;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) => InkWell(
    onTap: onTap,
    child: SizedBox(
      height: 42,
      child: Row(
        children: [
          const SizedBox(width: 12),
          Container(
            width: 11,
            height: 11,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              border: Border.all(color: color, width: 3),
            ),
          ),
          const SizedBox(width: 9),
          Expanded(
            child: Text(
              place?.name ?? placeholder,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: place == null
                  ? AppTextStyles.strong.copyWith(color: AppColors.faintIcon)
                  : AppTextStyles.strong,
            ),
          ),
          ?trailing,
        ],
      ),
    ),
  );
}

class _OptionButton extends StatelessWidget {
  const _OptionButton({
    required this.label,
    required this.onPressed,
    this.icon,
    this.opensMenu = false,
  });

  final String label;
  final VoidCallback onPressed;
  final IconData? icon;
  final bool opensMenu;

  @override
  Widget build(BuildContext context) => TextButton(
    onPressed: onPressed,
    style: TextButton.styleFrom(
      foregroundColor: AppColors.text,
      padding: const EdgeInsets.symmetric(horizontal: 8),
      minimumSize: const Size(0, 40),
    ),
    child: Row(
      spacing: 3,
      children: [
        if (icon != null) Icon(icon, size: 16),
        Text(
          label,
          style: const TextStyle(fontSize: 13.5, fontWeight: FontWeight.w600),
        ),
        if (opensMenu) const Icon(AppIcons.chevronDown, size: 15),
      ],
    ),
  );
}
