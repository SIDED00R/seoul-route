import 'package:latlong2/latlong.dart';

/// Google encoded polyline(정밀도 1e-5)을 좌표 목록으로 푼다. OTP legGeometry.points 형식.
List<LatLng> decodePolyline(String encoded) {
  final points = <LatLng>[];
  var index = 0;
  var latitudeE5 = 0;
  var longitudeE5 = 0;
  while (index < encoded.length) {
    int shift = 0;
    int result = 0;
    int chunk;
    do {
      chunk = encoded.codeUnitAt(index++) - 63;
      result |= (chunk & 0x1f) << shift;
      shift += 5;
    } while (chunk >= 0x20);
    latitudeE5 += (result & 1) != 0 ? ~(result >> 1) : (result >> 1);

    shift = 0;
    result = 0;
    do {
      chunk = encoded.codeUnitAt(index++) - 63;
      result |= (chunk & 0x1f) << shift;
      shift += 5;
    } while (chunk >= 0x20);
    longitudeE5 += (result & 1) != 0 ? ~(result >> 1) : (result >> 1);

    points.add(LatLng(latitudeE5 / 1e5, longitudeE5 / 1e5));
  }
  return points;
}
