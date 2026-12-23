import 'package:flutter/material.dart';

import '../theme/app_colors.dart';

// 지도 위에 얹는 조각들: 상태 표시줄 뒤 띠, 동그란 버튼, 아래 시트의 바탕과 손잡이.

const _roundShadow = [
  BoxShadow(color: AppColors.shadow, blurRadius: 8, offset: Offset(0, 2)),
];

const _sheetRadius = BorderRadius.vertical(top: Radius.circular(20));

/// 상태 표시줄 글자가 지도 글자와 섞이지 않게 까는 띠.
class StatusBarHaze extends StatelessWidget {
  const StatusBarHaze({super.key});

  @override
  Widget build(BuildContext context) => Align(
    alignment: Alignment.topCenter,
    child: ColoredBox(
      color: AppColors.statusBarHaze,
      child: SizedBox(
        width: double.infinity,
        height: MediaQuery.viewPaddingOf(context).top,
      ),
    ),
  );
}

/// 지도 위 동그란 버튼. onPressed 가 null 이면 받는 중으로 보고 도는 표시를 보여 준다.
class MapRoundButton extends StatelessWidget {
  const MapRoundButton({
    super.key,
    required this.icon,
    required this.tooltip,
    required this.onPressed,
    this.color = AppColors.primary,
  });

  final IconData icon;
  final String tooltip;
  final VoidCallback? onPressed;
  final Color color;

  static const size = 46.0;

  @override
  Widget build(BuildContext context) => DecoratedBox(
    decoration: const BoxDecoration(
      shape: BoxShape.circle,
      boxShadow: _roundShadow,
    ),
    child: Material(
      color: AppColors.surface,
      shape: const CircleBorder(),
      clipBehavior: Clip.antiAlias,
      child: SizedBox.square(
        dimension: size,
        child: onPressed == null
            ? const Padding(
                padding: EdgeInsets.all(14),
                child: CircularProgressIndicator(strokeWidth: 2),
              )
            : IconButton(
                tooltip: tooltip,
                onPressed: onPressed,
                icon: Icon(icon, size: 23, color: color),
              ),
      ),
    ),
  );
}

/// 지도 위로 올라오는 시트의 바탕. 안의 ListTile·버튼이 물결을 그릴 Material 이기도 하다.
class MapSheetSurface extends StatelessWidget {
  const MapSheetSurface({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) => DecoratedBox(
    decoration: const BoxDecoration(
      borderRadius: _sheetRadius,
      boxShadow: [
        BoxShadow(
          color: AppColors.shadow,
          blurRadius: 16,
          offset: Offset(0, -3),
        ),
      ],
    ),
    child: Material(
      color: AppColors.surface,
      borderRadius: _sheetRadius,
      clipBehavior: Clip.antiAlias,
      child: child,
    ),
  );
}

/// 끌어 올릴 수 있는 시트의 손잡이.
class SheetGrip extends StatelessWidget {
  const SheetGrip({super.key});

  @override
  Widget build(BuildContext context) => Center(
    child: Container(
      width: 36,
      height: 4,
      margin: const EdgeInsets.only(top: 9, bottom: 6),
      decoration: BoxDecoration(
        color: AppColors.grip,
        borderRadius: BorderRadius.circular(2),
      ),
    ),
  );
}
