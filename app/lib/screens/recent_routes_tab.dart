import 'package:flutter/material.dart';

import '../api/client.dart';
import '../auth/login_expired_message.dart';
import '../models/recent_route.dart';
import 'plan_screen.dart';

/// 홈의 "최근 경로" 탭. 계정에 쌓인 지난 검색을 새 것부터 보여 주고, 고르면 길찾기 탭에 그 출발·도착을 채운다.
class RecentRoutesTab extends StatefulWidget {
  const RecentRoutesTab({
    super.key,
    required this.api,
    required this.ready,
    required this.onPick,
    this.refreshKey = 0,
  });

  final ApiClient api;

  /// 서버 주소·토큰이 설정돼 있는지. 아니면 불러오지 않고 안내만 보여 준다.
  final bool ready;

  /// 홈이 이 탭에 들어올 때마다 올린다. 값이 바뀌면 목록을 새로 받는다 — 길찾기 탭에서 방금 찾은 경로가 바로 보이게.
  final int refreshKey;

  final void Function(PlanScreenPreset) onPick;

  @override
  State<RecentRoutesTab> createState() => _RecentRoutesTabState();
}

class _RecentRoutesTabState extends State<RecentRoutesTab> {
  List<RecentRoute>? _routes;
  String _error = '';
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    if (widget.ready) _load();
  }

  @override
  void didUpdateWidget(RecentRoutesTab old) {
    super.didUpdateWidget(old);
    if (!widget.ready) return;
    // 계정이나 서버가 바뀌면 남아 있는 목록은 남의 기록이다. 먼저 비우고 새로 받는다.
    if (widget.api.token != old.api.token ||
        widget.api.baseUrl != old.api.baseUrl) {
      setState(() => _routes = null);
      _load();
      return;
    }
    // 설정을 채운 직후, 그리고 이 탭에 들어올 때마다(길찾기 탭에서 방금 찾은 경로가 보이게) 새로 받는다.
    if (!old.ready || widget.refreshKey != old.refreshKey) _load();
  }

  /// 조회 세대. 요청이 겹치면 마지막 것만 화면에 반영한다.
  int _loadGeneration = 0;

  Future<void> _load() async {
    final generation = ++_loadGeneration;
    final api = widget.api;
    setState(() {
      _busy = true;
      _error = '';
    });
    try {
      final routes = await api.fetchRecentRoutes();
      if (mounted && generation == _loadGeneration) {
        setState(() => _routes = routes);
      }
    } on ApiException catch (e) {
      if (mounted && generation == _loadGeneration) {
        setState(
          () => _error = e.status == 401
              ? loginExpiredMessage
              : '실패: ${e.message}',
        );
      }
    } catch (e) {
      if (mounted && generation == _loadGeneration) {
        setState(() => _error = '연결 실패: $e');
      }
    } finally {
      if (mounted && generation == _loadGeneration) {
        setState(() => _busy = false);
      }
    }
  }

  Future<void> _clear() async {
    final yes = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: const Text('최근 경로를 모두 지울까요?'),
        content: const Text('계정에 저장된 지난 검색 기록이 사라집니다. 되돌릴 수 없습니다.'),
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
    // 한 번 더 올린다. 버려진 조회는 _busy 를 못 내리니 여기서 내린다.
    _loadGeneration++;
    setState(() => _busy = false);
    try {
      await widget.api.clearRecentRoutes();
      _loadGeneration++;
      if (mounted) {
        setState(() {
          _routes = [];
          _busy = false;
        });
      }
    } catch (e) {
      if (mounted) setState(() => _error = '삭제 실패: $e');
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.ready) {
      return const Center(
        child: Padding(
          padding: EdgeInsets.all(24),
          child: Text('서버 주소와 토큰을 먼저 설정하세요.'),
        ),
      );
    }
    final routes = _routes;
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.symmetric(vertical: 8),
        children: [
          if (_busy && routes == null)
            const Center(
              child: Padding(
                padding: EdgeInsets.all(24),
                child: CircularProgressIndicator(),
              ),
            ),
          if (_error.isNotEmpty)
            Padding(padding: const EdgeInsets.all(16), child: Text(_error)),
          if (routes != null && routes.isEmpty && _error.isEmpty)
            const Padding(
              padding: EdgeInsets.all(24),
              child: Text(
                '아직 찾아본 경로가 없습니다.\n길찾기 탭에서 경로를 찾으면 여기에 쌓입니다.',
                textAlign: TextAlign.center,
              ),
            ),
          for (final route in routes ?? const <RecentRoute>[])
            _buildRouteTile(route),
          if (routes != null && routes.isNotEmpty) _clearButton(),
        ],
      ),
    );
  }

  Widget _buildRouteTile(RecentRoute route) => ListTile(
    leading: const Icon(Icons.history),
    title: Text(route.label),
    subtitle: Text(
      [
        if (route.note.isNotEmpty) route.note,
        if (route.searchedAt != null) _formatWhen(route.searchedAt!),
      ].join(' · '),
    ),
    trailing: const Icon(Icons.chevron_right),
    onTap: () => widget.onPick(PlanScreenPreset(route.request)),
  );

  Widget _clearButton() => Padding(
    padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
    child: OutlinedButton.icon(
      onPressed: _clear,
      icon: const Icon(Icons.delete_outline),
      label: const Text('최근 경로 모두 지우기'),
    ),
  );

  /// "방금 · 12분 전 · 3시간 전 · 09-17". 정확한 시각은 필요 없고 얼마나 지났는지만 본다.
  static String _formatWhen(DateTime time) {
    final elapsed = DateTime.now().difference(time);
    if (elapsed.inMinutes < 1) return '방금';
    if (elapsed.inMinutes < 60) return '${elapsed.inMinutes}분 전';
    if (elapsed.inHours < 24) return '${elapsed.inHours}시간 전';
    final local = time.toLocal();
    return '${local.month.toString().padLeft(2, '0')}-${local.day.toString().padLeft(2, '0')}';
  }
}
