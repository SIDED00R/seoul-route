import 'package:flutter/widgets.dart';

import 'guide_session.dart';

/// 지금 진행 중인 안내 하나. 안내 화면을 닫아도 여기에 남아 있어 홈이 보여 주고, 다시 열 수 있다.
/// 안내는 한 번에 하나만 둔다 — 위치 스트림과 알림창이 하나뿐이다.
class ActiveGuide {
  ActiveGuide._();

  static final ActiveGuide instance = ActiveGuide._();

  /// 진행 중인 안내. 없으면 null. 화면은 이 값을 듣는다.
  final ValueNotifier<GuideSession?> session = ValueNotifier<GuideSession?>(
    null,
  );

  GuideSession? get current => session.value;

  /// 새 안내를 건다. 스스로 끝났거나 시작하지 못한 앞 안내가 남아 있으면 놓는다(서버 trip 은 닫지 않는다).
  void set(GuideSession next) {
    final old = session.value;
    session.value = next;
    old?.dispose();
  }

  /// 안내를 치운다. 서버 trip 은 닫지 않으므로 먼저 end() 를 부른다.
  void clear() {
    final old = session.value;
    session.value = null;
    old?.dispose();
  }
}

/// 안내가 바뀌거나 진행될 때마다 다시 그린다. 안내 중이 아니거나 안내가 스스로 끝났으면 builder 는 null 을 받는다.
class RunningGuideBuilder extends StatelessWidget {
  const RunningGuideBuilder({super.key, required this.builder, this.child});

  final ValueWidgetBuilder<GuideSession?> builder;
  final Widget? child;

  @override
  Widget build(BuildContext context) => ValueListenableBuilder(
    valueListenable: ActiveGuide.instance.session,
    builder: (_, session, child) => ListenableBuilder(
      listenable: Listenable.merge([session]),
      builder: (context, child) => builder(
        context,
        session == null || session.ended ? null : session,
        child,
      ),
      child: child,
    ),
    child: child,
  );
}
