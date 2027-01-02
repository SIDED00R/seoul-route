import 'package:flutter/material.dart';

import '../api_client.dart';
import '../failure_message.dart';
import '../place/place.dart';
import '../theme/app_colors.dart';
import '../theme/app_icons.dart';
import '../theme/app_theme.dart';
import 'recent_destination.dart';

/// 홈 시트의 최근 목적지. 계정에 쌓인 것을 새 것부터 보여 주고, 고르면 지금 위치에서 그곳까지 찾게 한다.
/// 스스로 스크롤하지 않는다. 시트의 목록 안에 넣는다.
class RecentDestinationsSection extends StatefulWidget {
  const RecentDestinationsSection({
    super.key,
    required this.api,
    required this.onPick,
    this.refreshKey = 0,
  });

  final ApiClient api;

  /// 홈이 다른 화면에서 돌아올 때마다 올린다. 값이 바뀌면 목록을 새로 받는다 — 방금 찾은 목적지가 바로 보이게.
  final int refreshKey;

  final void Function(Place destination) onPick;

  @override
  State<RecentDestinationsSection> createState() =>
      _RecentDestinationsSectionState();
}

class _RecentDestinationsSectionState extends State<RecentDestinationsSection> {
  List<RecentDestination>? _destinations;
  String _error = '';
  int _generation = 0; // 조회 세대. 요청이 겹치면 마지막 것만 화면에 반영한다

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void didUpdateWidget(RecentDestinationsSection old) {
    super.didUpdateWidget(old);
    if (widget.api.token != old.api.token ||
        widget.api.baseUrl != old.api.baseUrl) {
      // 계정이나 서버가 바뀌면 남아 있는 목록은 남의 기록이다. 먼저 비우고 새로 받는다.
      _destinations = null;
      _load();
    } else if (widget.refreshKey != old.refreshKey) {
      _load();
    }
  }

  Future<void> _load() async {
    final generation = ++_generation;
    List<RecentDestination>? destinations;
    var error = '';
    try {
      destinations = await widget.api.fetchRecentDestinations();
    } catch (e) {
      error = describeFailure(e);
    }
    if (!mounted || generation != _generation) return;
    setState(() {
      _destinations = destinations ?? _destinations;
      _error = error;
    });
  }

  Future<void> _clear() async {
    final yes = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: const Text('최근 목적지를 모두 지울까요?'),
        content: const Text('계정에 저장된 기록이 사라집니다. 되돌릴 수 없습니다.'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext, false),
            child: const Text('취소'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialogContext, true),
            child: const Text('모두 지우기'),
          ),
        ],
      ),
    );
    if (yes != true) return;
    // 세대를 올리면 진행 중인 조회의 결과가 버려진다. 삭제를 기다리는 동안 시작된 조회도 버려야 해서 끝난 뒤
    // 한 번 더 올린다.
    _generation++;
    try {
      await widget.api.clearRecentDestinations();
      _generation++;
      if (mounted) {
        setState(() {
          _destinations = [];
          _error = '';
        });
      }
    } catch (e) {
      if (mounted) setState(() => _error = '삭제 실패: ${describeFailure(e)}');
    }
  }

  @override
  Widget build(BuildContext context) {
    final destinations = _destinations;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _buildTitle(canClear: destinations != null && destinations.isNotEmpty),
        if (_error.isNotEmpty)
          _buildError()
        else if (destinations == null)
          const Padding(
            padding: EdgeInsets.all(24),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (destinations.isEmpty)
          const Padding(
            padding: EdgeInsets.fromLTRB(20, 8, 20, 24),
            child: Text('열어 본 경로의 목적지가 여기에 쌓입니다.', style: AppTextStyles.small),
          ),
        for (final destination in destinations ?? const <RecentDestination>[])
          _buildTile(destination),
      ],
    );
  }

  Widget _buildTitle({required bool canClear}) => SizedBox(
    height: 44,
    child: Padding(
      padding: const EdgeInsets.only(left: 20, right: 10),
      child: Row(
        children: [
          const Text('최근 목적지', style: AppTextStyles.sectionTitle),
          const Spacer(),
          if (canClear)
            TextButton(
              onPressed: _clear,
              child: const Text('모두 지우기', style: AppTextStyles.small),
            ),
        ],
      ),
    ),
  );

  Widget _buildError() => Padding(
    padding: const EdgeInsets.fromLTRB(20, 4, 20, 12),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: 10,
      children: [
        Text(_error),
        FilledButton.tonal(
          onPressed: () {
            setState(() => _error = '');
            _load();
          },
          child: const Text('다시 받기'),
        ),
      ],
    ),
  );

  Widget _buildTile(RecentDestination destination) => InkWell(
    onTap: () => widget.onPick(destination.place),
    child: Container(
      margin: const EdgeInsets.symmetric(horizontal: 20),
      padding: const EdgeInsets.symmetric(vertical: 13),
      decoration: const BoxDecoration(
        border: Border(top: BorderSide(color: AppColors.divider)),
      ),
      child: Row(
        spacing: 11,
        children: [
          const Icon(AppIcons.history, size: 19, color: AppColors.faintIcon),
          Expanded(child: Text(destination.label, style: AppTextStyles.strong)),
          if (destination.searchedAt != null)
            Text(
              _formatWhen(destination.searchedAt!),
              style: AppTextStyles.small,
            ),
        ],
      ),
    ),
  );

  /// "방금", "12분 전", "3시간 전", "9월 17일". 정확한 시각은 필요 없고 얼마나 지났는지만 본다.
  static String _formatWhen(DateTime time) {
    final elapsed = DateTime.now().difference(time);
    if (elapsed.inMinutes < 1) return '방금';
    if (elapsed.inMinutes < 60) return '${elapsed.inMinutes}분 전';
    if (elapsed.inHours < 24) return '${elapsed.inHours}시간 전';
    final local = time.toLocal();
    return '${local.month}월 ${local.day}일';
  }
}
