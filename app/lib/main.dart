import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'guide/guide_overlay.dart';
import 'home_screen.dart';
import 'settings/settings_store.dart';

// 서울 길찾기 앱. 폴더는 경로 찾기 route/, 장소 place/, 안내 guide/ 처럼 도메인으로 나누고 그 도메인의 화면·위젯도 같은
// 폴더에 둔다. 한 도메인에 속하지 않는 홈 화면, 서버 호출(ApiClient), 앱 뒤로 보내기, 빌드 환경(flavor)은
// lib/ 바로 아래에 둔다.
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final settings = await SettingsStore().load();
  runApp(SeoulRouteApplication(settings: settings));
}

@pragma('vm:entry-point')
void overlayMain() => runGuideOverlay();

class SeoulRouteApplication extends StatelessWidget {
  const SeoulRouteApplication({super.key, required this.settings});

  final Settings settings;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: '서울 길찾기',
      theme: ThemeData(colorSchemeSeed: Colors.teal, useMaterial3: true),
      // 날짜·시각 선택 창과 기본 버튼 글자를 한국어로.
      locale: const Locale('ko'),
      supportedLocales: const [Locale('ko')],
      localizationsDelegates: GlobalMaterialLocalizations.delegates,
      home: HomeScreen(settings: settings),
    );
  }
}
