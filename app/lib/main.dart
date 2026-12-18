import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'guide/guide_overlay.dart';
import 'screens/home_screen.dart';
import 'settings/settings_store.dart';

// 서울 길찾기 앱. 화면은 screens/, 서버 호출은 api/, 경로 찾기 요청·결과는 route/, 장소는 place/ 에 둔다.
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final settings = await SettingsStore().load();
  runApp(SeoulRouteApp(settings: settings));
}

@pragma('vm:entry-point')
void overlayMain() => runGuideOverlay();

class SeoulRouteApp extends StatelessWidget {
  const SeoulRouteApp({super.key, required this.settings});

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
