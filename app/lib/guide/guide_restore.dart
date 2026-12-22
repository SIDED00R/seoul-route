import 'package:geolocator/geolocator.dart';

import '../api_client.dart';
import 'active_guide.dart';
import 'guide_session.dart';
import 'guide_store.dart';

/// 앱이 켜질 때 디스크에 남은 안내를 되살려 저장된 구간부터 이어간다. 남은 것이 없거나 이미 안내 중이면 false.
/// 위치 권한·기기 위치가 준비되지 않았으면 남은 안내를 그대로 두고 물러나, 갖춰진 다음 실행에서 되살린다.
/// 권한을 새로 묻지는 않는다 — 앱을 열자마자 권한 창을 띄우지 않는다.
Future<bool> restoreGuide(
  ApiClient api, {
  GuideStore store = const GuideStore(),
}) async {
  if (ActiveGuide.instance.current != null) return false;
  final snapshot = await store.load();
  if (snapshot == null) return false;
  final permission = await Geolocator.checkPermission();
  if (permission == LocationPermission.denied ||
      permission == LocationPermission.deniedForever) {
    return false;
  }
  if (!await Geolocator.isLocationServiceEnabled()) return false;
  // 위 두 호출은 플랫폼을 다녀오므로 그동안 이벤트 루프가 돈다. 그 사이 새 안내가 걸렸으면 덮어쓰지 않는다.
  if (ActiveGuide.instance.current != null) return false;
  final session = GuideSession.resume(snapshot, api: api, store: store);
  ActiveGuide.instance.set(session);
  await session.start();
  return true;
}
