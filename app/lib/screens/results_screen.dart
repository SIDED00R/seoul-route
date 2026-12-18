import 'package:flutter/material.dart';

import '../api/client.dart';
import '../format/stay.dart';
import '../models/itinerary.dart';
import '../models/plan_request.dart';
import '../models/result_sort.dart';
import '../widgets/mode_icon.dart';
import 'detail_screen.dart';

/// 경로 후보 목록. 처음에는 최소시간순으로 보여 주고, 위의 전환으로 서버 순서(추천순)로 바꿔 볼 수 있다.
class ResultsScreen extends StatefulWidget {
  const ResultsScreen({
    super.key,
    required this.api,
    required this.request,
    required this.result,
  });

  final ApiClient api;
  final PlanRequest request;
  final PlanResult result;

  @override
  State<ResultsScreen> createState() => _ResultsScreenState();
}

class _ResultsScreenState extends State<ResultsScreen> {
  ResultSort _sort = ResultSort.fastest;

  @override
  Widget build(BuildContext context) {
    final request = widget.request;
    final result = widget.result;
    final itineraries = sortItineraries(result.itineraries, _sort);
    return Scaffold(
      appBar: AppBar(
        title: Text('${request.origin.name} → ${request.destination.name}'),
      ),
      body: itineraries.isEmpty
          ? Center(
              child: Padding(
                padding: const EdgeInsets.all(24),
                child: Text(
                  result.reason ?? '경로 없음',
                  textAlign: TextAlign.center,
                ),
              ),
            )
          : Column(
              children: [
                _sortBar(),
                if (request.totalStayMinutes > 0)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    child: Text(
                      '소요 시간에 경유지 체류 ${formatStay(request.totalStayMinutes)}이 들어 있습니다',
                      style: Theme.of(context).textTheme.bodySmall,
                    ),
                  ),
                Expanded(child: _list(itineraries)),
              ],
            ),
    );
  }

  Widget _sortBar() => Padding(
    padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
    child: SegmentedButton<ResultSort>(
      segments: [
        for (final sort in ResultSort.values)
          ButtonSegment(value: sort, label: Text(sort.label)),
      ],
      selected: {_sort},
      showSelectedIcon: false,
      style: const ButtonStyle(visualDensity: VisualDensity.compact),
      onSelectionChanged: (selection) =>
          setState(() => _sort = selection.first),
    ),
  );

  Widget _list(List<Itinerary> itineraries) {
    return ListView.separated(
      itemCount: itineraries.length + 1,
      separatorBuilder: (_, _) => const Divider(height: 1),
      itemBuilder: (context, i) {
        if (i == itineraries.length) {
          return Padding(
            padding: const EdgeInsets.all(12),
            child: Text(
              widget.result.note ?? '',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          );
        }
        return _buildTile(context, itineraries[i], i + 1);
      },
    );
  }

  Widget _buildTile(BuildContext context, Itinerary itinerary, int rank) {
    return ListTile(
      leading: CircleAvatar(child: Text('$rank')),
      title: Text(
        '${itinerary.minutes}분 · 환승 ${itinerary.transfers}회 · '
        '도보 ${(itinerary.walkDistanceMeters / 1000).toStringAsFixed(1)}km',
      ),
      subtitle: Wrap(
        spacing: 4,
        runSpacing: 4,
        children: [
          // 출발·도착 시각은 칩 위 한 줄을 다 쓴다.
          if (itinerary.timeRangeLabel != null)
            SizedBox(
              width: double.infinity,
              child: Text(itinerary.timeRangeLabel!),
            ),
          // 출발 대기·실시간 배지는 수단 칩 앞에 둔다.
          for (final label in [
            itinerary.departLabel,
            itinerary.realtimeLabel,
            itinerary.crossingLabel,
            itinerary.replannedLabel,
          ])
            if (label != null) _buildBadge(label),
          for (final leg in itinerary.legs) _buildLegChip(leg),
        ],
      ),
      onTap: () => Navigator.push(
        context,
        MaterialPageRoute(
          builder: (_) => DetailScreen(
            api: widget.api,
            request: widget.request,
            itinerary: itinerary,
            index: rank,
          ),
        ),
      ),
    );
  }

  Widget _buildBadge(String label) => Chip(
    label: Text(label, style: const TextStyle(fontSize: 12)),
    backgroundColor: Colors.teal.shade50,
    padding: EdgeInsets.zero,
    visualDensity: VisualDensity.compact,
  );

  /// 노선 색이 있으면 칩을 그 색으로 칠한다(2호선 초록처럼). 없으면 기본 흰 칩에 수단 색 아이콘.
  Widget _buildLegChip(Leg leg) => Chip(
    avatar: Icon(
      resolveModeIcon(leg),
      size: 16,
      color: leg.color.isEmpty
          ? resolveModeColor(leg)
          : resolveLegTextColor(leg),
    ),
    label: Text(
      '${leg.label} ${(leg.durationSeconds / 60).round()}분',
      style: leg.color.isEmpty
          ? null
          : TextStyle(color: resolveLegTextColor(leg)),
    ),
    backgroundColor: leg.color.isEmpty ? null : resolveModeColor(leg),
    padding: EdgeInsets.zero,
    visualDensity: VisualDensity.compact,
  );
}
