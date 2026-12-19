import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/route/polyline.dart';

void main() {
  // https://developers.google.com/maps/documentation/utilities/polylinealgorithm 의 예제
  test('decodePolyline with the Google docs example returns its points', () {
    expect(decodePolyline('_p~iF~ps|U_ulLnnqC_mqNvxq`@'), const [
      LatLng(38.5, -120.2),
      LatLng(40.7, -120.95),
      LatLng(43.252, -126.453),
    ]);
  });
}
