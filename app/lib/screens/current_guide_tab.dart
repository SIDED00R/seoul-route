import 'package:flutter/material.dart';

import '../format/clock.dart';
import '../format/leg_endpoint_name.dart';
import '../guide/active_guide.dart';
import '../guide/guide_session.dart';
import '../widgets/mode_icon.dart';
import 'guide_screen.dart';

/// 홈의 "현재 경로" 탭. 진행 중인 안내를 요약해 보여 주고 안내 화면으로 돌아가게 한다. 안내 중이 아니면 비어 있다.
class CurrentGuideTab extends StatelessWidget {
  const CurrentGuideTab({super.key, this.onEnded});

  /// 안내가 끝나 탭이 비었을 때 홈에 알린다(탭 배지를 지우려고).
  final VoidCallback? onEnded;

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder(
      valueListenable: ActiveGuide.instance.session,
      builder: (context, session, _) {
        if (session == null || session.ended) {
          return const Center(
            child: Padding(
              padding: EdgeInsets.all(24),
              child: Text(
                '안내 중인 경로가 없습니다.\n길찾기 탭에서 경로를 찾아 안내를 시작하세요.',
                textAlign: TextAlign.center,
              ),
            ),
          );
        }
        return _Summary(session: session, onEnded: onEnded);
      },
    );
  }
}

class _Summary extends StatefulWidget {
  const _Summary({required this.session, this.onEnded});

  final GuideSession session;
  final VoidCallback? onEnded;

  @override
  State<_Summary> createState() => _SummaryState();
}

class _SummaryState extends State<_Summary> {
  @override
  void initState() {
    super.initState();
    widget.session.addListener(_handleSessionChanged);
  }

  /// 안내를 갈아타면 이 상태는 그대로 남고 새 세션만 전달된다. 구독을 옮긴다.
  @override
  void didUpdateWidget(_Summary old) {
    super.didUpdateWidget(old);
    if (identical(old.session, widget.session)) return;
    old.session.removeListener(_handleSessionChanged);
    widget.session.addListener(_handleSessionChanged);
  }

  @override
  void dispose() {
    widget.session.removeListener(_handleSessionChanged);
    super.dispose();
  }

  void _handleSessionChanged() {
    if (!mounted) return;
    setState(() {});
    if (widget.session.ended) widget.onEnded?.call();
  }

  @override
  Widget build(BuildContext context) {
    final session = widget.session;
    final leg = session.tracker.current;
    final arrival = session.arrival;
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Card(
          child: ListTile(
            leading: Icon(resolveModeIcon(leg), color: resolveModeColor(leg)),
            title: Text(
              session.instr.now,
              style: const TextStyle(fontWeight: FontWeight.bold),
            ),
            subtitle: Text(
              '${arrival == null ? '' : '도착 예정 ${formatClock(arrival.toLocal())} · '}남은 ${session.remainMinutes}분\n'
              '다음: ${session.instr.next}',
            ),
            isThreeLine: true,
          ),
        ),
        _buildRouteTile(session),
        const SizedBox(height: 8),
        FilledButton.icon(
          onPressed: () => Navigator.push(
            context,
            MaterialPageRoute(builder: (_) => GuideScreen.resume(session)),
          ),
          icon: const Icon(Icons.navigation),
          label: const Text('안내 화면으로'),
        ),
      ],
    );
  }

  Widget _buildRouteTile(GuideSession session) {
    final first = session.itinerary.legs.first;
    final last = session.itinerary.legs.last;
    final origin = resolveLegEndpointName(
      session.request,
      first.fromName,
      first.fromLatitude,
      first.fromLongitude,
    );
    final destination = resolveLegEndpointName(
      session.request,
      last.toName,
      last.toLatitude,
      last.toLongitude,
    );
    return ListTile(
      leading: const Icon(Icons.route),
      title: Text('$origin → $destination'),
      subtitle: Text(
        '구간 ${session.tracker.index + 1}/${session.tracker.legs.length} · '
        '${formatClock(session.startedAt.toLocal())} 시작 · ${session.status}',
      ),
    );
  }
}
