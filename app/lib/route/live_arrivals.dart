import 'dart:async';

import 'package:flutter/material.dart';

import '../api_client.dart';
import '../guide/instruction/next_arrival_board.dart';
import '../itinerary/itinerary.dart';
import '../theme/app_theme.dart';

/// 구간을 타는 곳의 다음 차("다음 버스 3분 뒤, 12분 뒤"). 화면을 보고 있는 동안 계속 새로 받는다.
class LiveArrivals extends StatefulWidget {
  const LiveArrivals({super.key, required this.api, required this.leg});

  final ApiClient api;
  final Leg leg;

  @override
  State<LiveArrivals> createState() => _LiveArrivalsState();
}

class _LiveArrivalsState extends State<LiveArrivals> {
  /// 남은 시간을 고쳐 적는 간격. 서버에는 NextArrivalBoard 가 더 드물게 묻는다.
  static const _tickInterval = Duration(seconds: 10);

  late final NextArrivalBoard _board = NextArrivalBoard(
    widget.api,
    DateTime.now,
  );
  late final Timer _ticker;
  bool _answered = false;

  @override
  void initState() {
    super.initState();
    _ticker = Timer.periodic(_tickInterval, (_) => _refreshIfVisible());
    unawaited(_refresh());
  }

  @override
  void dispose() {
    _ticker.cancel();
    super.dispose();
  }

  /// 안내 화면에 가렸거나 앱이 뒤에 있으면 묻지 않는다.
  void _refreshIfVisible() {
    final state = WidgetsBinding.instance.lifecycleState;
    final isForeground = state == null || state == AppLifecycleState.resumed;
    if (isForeground && (ModalRoute.of(context)?.isCurrent ?? true)) {
      unawaited(_refresh());
    }
  }

  Future<void> _refresh() async {
    await _board.refresh(widget.leg);
    if (mounted) setState(() => _answered = true);
  }

  @override
  Widget build(BuildContext context) {
    final text = _answered ? _board.describe() : '도착 정보 확인 중';
    return text.isEmpty
        ? const SizedBox.shrink()
        : Text(text, style: AppTextStyles.smallAlert);
  }
}
