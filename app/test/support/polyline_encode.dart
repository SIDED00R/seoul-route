import 'package:latlong2/latlong.dart';

/// 좌표 목록을 Google encoded polyline(1e-5)으로 만든다. 서버 응답을 흉내 내는 테스트 전용 도우미다
/// (앱은 디코딩만 한다).
String encodePolyline(List<LatLng> points) {
  final buffer = StringBuffer();
  var latitudeE5 = 0, longitudeE5 = 0;
  for (final p in points) {
    final latitudeNow = (p.latitude * 1e5).round(),
        longitudeNow = (p.longitude * 1e5).round();
    _chunk(buffer, latitudeNow - latitudeE5);
    _chunk(buffer, longitudeNow - longitudeE5);
    latitudeE5 = latitudeNow;
    longitudeE5 = longitudeNow;
  }
  return buffer.toString();
}

void _chunk(StringBuffer buffer, int value) {
  var x = value < 0 ? ~(value << 1) : (value << 1);
  while (x >= 0x20) {
    buffer.writeCharCode((0x20 | (x & 0x1f)) + 63);
    x >>= 5;
  }
  buffer.writeCharCode(x + 63);
}
