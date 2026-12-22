import 'package:latlong2/latlong.dart';

/// 좌표 목록을 Google encoded polyline(1e-5)으로 만든다. 서버 응답을 흉내 내는 테스트 전용 도우미다
/// (앱은 디코딩만 한다).
String encodePolyline(List<LatLng> points) {
  final buffer = StringBuffer();
  var latitudeE5 = 0, longitudeE5 = 0;
  for (final point in points) {
    final latitudeNow = (point.latitude * 1e5).round(),
        longitudeNow = (point.longitude * 1e5).round();
    _writeChunks(buffer, latitudeNow - latitudeE5);
    _writeChunks(buffer, longitudeNow - longitudeE5);
    latitudeE5 = latitudeNow;
    longitudeE5 = longitudeNow;
  }
  return buffer.toString();
}

void _writeChunks(StringBuffer buffer, int value) {
  var remaining = value < 0 ? ~(value << 1) : (value << 1);
  while (remaining >= 0x20) {
    buffer.writeCharCode((0x20 | (remaining & 0x1f)) + 63);
    remaining >>= 5;
  }
  buffer.writeCharCode(remaining + 63);
}
