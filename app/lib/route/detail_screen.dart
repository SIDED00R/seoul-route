import 'package:flutter/material.dart';

import '../api_client.dart';
import '../guide/active_guide.dart';
import '../guide/guide_screen.dart';
import '../guide/replace_guide_confirm.dart';
import '../map/map_overlays.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'itinerary.dart';
import 'itinerary_facts.dart';
import 'leg_timeline.dart';
import 'plan_request.dart';
import 'route_map.dart';

/// 경로 상세: 지도 전체에 경로를 그리고, 아래에서 올라오는 시트에 구간을 시간 순서로 보여 준다.
class DetailScreen extends StatelessWidget {
  const DetailScreen({
    super.key,
    required this.api,
    required this.request,
    required this.itinerary,
  });

  final ApiClient api;
  final PlanRequest request;
  final Itinerary itinerary;

  static const _sheetFraction = 0.5; // 처음 열렸을 때 시트가 차지하는 몫
  static const _startBarHeight = 72.0;

  /// 안내를 시작한다. 다른 여정으로 이미 안내 중이면 물어보고, 그 안내를 끝낸 뒤에 시작한다 —
  /// 안내는 한 번에 하나뿐이다(위치 스트림·알림창이 하나). 끝내지 못했으면 한 번 더 묻는다.
  /// 기다리는 동안 다른 안내가 걸렸으면 시작하지 않는다.
  Future<void> _startGuide(BuildContext context) async {
    final running = ActiveGuide.instance.current;
    if (running != null &&
        !running.ended &&
        !identical(running.itinerary, itinerary)) {
      if (!await confirmReplaceGuide(context)) return;
      // end() 가 null 이면 못 보낸 샘플이 남았거나 trip 을 닫지 못한 것이다. 사용자에게 사유를 보이고 버릴지 묻는다.
      if (await running.end() == null) {
        if (!context.mounted ||
            !await confirmDiscardGuide(context, running.status)) {
          return;
        }
      }
      final current = ActiveGuide.instance.current;
      if (identical(current, running)) {
        ActiveGuide.instance.clear();
      } else if (current != null && !current.ended) {
        return;
      }
    }
    if (!context.mounted) return;
    await Navigator.push(
      context,
      MaterialPageRoute(
        builder: (_) =>
            GuideScreen(api: api, request: request, itinerary: itinerary),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final inset = MediaQuery.viewPaddingOf(context);
    final barHeight = _startBarHeight + inset.bottom;
    return Scaffold(
      body: Stack(
        children: [
          LayoutBuilder(
            builder: (_, constraints) => _buildMap(
              top: inset.top,
              sheetHeight:
                  (constraints.maxHeight - barHeight) * _sheetFraction +
                  barHeight,
            ),
          ),
          const StatusBarHaze(),
          Positioned(
            left: 14,
            top: inset.top + 10,
            child: MapRoundButton(
              icon: AppIcons.back,
              tooltip: '뒤로',
              color: AppColors.text,
              onPressed: () => Navigator.pop(context),
            ),
          ),
          Positioned.fill(bottom: barHeight, child: _buildSheet()),
          Align(
            alignment: Alignment.bottomCenter,
            child: _buildStartBar(context, inset.bottom),
          ),
        ],
      ),
    );
  }

  Widget _buildMap({required double top, required double sheetHeight}) =>
      RouteMap(
        api: api,
        request: request,
        itinerary: itinerary,
        padding: EdgeInsets.fromLTRB(40, top + 60, 40, sheetHeight + 28),
        attributionBottom: sheetHeight,
      );

  Widget _buildSheet() => DraggableScrollableSheet(
    initialChildSize: _sheetFraction,
    minChildSize: 0.2,
    maxChildSize: 0.88,
    snap: true,
    snapSizes: const [_sheetFraction],
    builder: (context, controller) => MapSheetSurface(
      child: ListView(
        controller: controller,
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 12),
        children: [
          const SheetGrip(),
          _buildTimes(),
          _buildSummary(),
          const SizedBox(height: 16),
          LegTimeline(request: request, itinerary: itinerary),
        ],
      ),
    ),
  );

  Widget _buildTimes() => Row(
    crossAxisAlignment: CrossAxisAlignment.baseline,
    textBaseline: TextBaseline.alphabetic,
    children: [
      Text('${itinerary.minutes}분', style: AppTextStyles.hugeTime),
      if (itinerary.startClock.isNotEmpty)
        Expanded(
          child: Text(
            '${itinerary.startClock} 출발, ${itinerary.endClock} 도착',
            textAlign: TextAlign.end,
            style: AppTextStyles.strong,
          ),
        ),
    ],
  );

  Widget _buildSummary() => Row(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Expanded(
        child: ItineraryFacts(
          facts: [
            itinerary.transferWalkLabel,
            ?itinerary.departLabel,
            ?itinerary.crossingLabel,
            ?itinerary.replannedLabel,
          ],
        ),
      ),
      if (itinerary.realtimeLabel != null)
        Text(itinerary.realtimeLabel!, style: AppTextStyles.smallAlert),
    ],
  );

  Widget _buildStartBar(BuildContext context, double bottomInset) => Material(
    color: AppColors.surface,
    child: Padding(
      padding: EdgeInsets.fromLTRB(16, 10, 16, 10 + bottomInset),
      child: FilledButton.icon(
        style: wideButtonStyle,
        onPressed: () => _startGuide(context),
        icon: const Icon(AppIcons.navigation),
        label: const Text('안내 시작'),
      ),
    ),
  );
}
