import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'guide/guide_overlay_view.dart';
import 'home_screen.dart';
import 'map/kakao_map_view.dart';
import 'settings/settings_store.dart';
import 'theme/app_theme.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await initializeKakaoMap();
  final settings = await SettingsStore().load();
  runApp(_SeoulRouteApplication(settings: settings));
}

@pragma('vm:entry-point')
void overlayMain() => runGuideOverlay();

class _SeoulRouteApplication extends StatelessWidget {
  const _SeoulRouteApplication({required this.settings});

  final Settings settings;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: '서울 길찾기',
      theme: buildAppTheme(),
      // 상태 표시줄 글자색은 마지막에 정한 화면의 것이 남는다. 따로 정하지 않은 화면은 어두운 글자로 되돌린다.
      builder: (_, child) =>
          AnnotatedRegion(value: SystemUiOverlayStyle.dark, child: child!),
      // 날짜·시각 선택 창과 기본 버튼 글자를 한국어로.
      locale: const Locale('ko'),
      supportedLocales: const [Locale('ko')],
      localizationsDelegates: GlobalMaterialLocalizations.delegates,
      home: HomeScreen(settings: settings),
    );
  }
}
