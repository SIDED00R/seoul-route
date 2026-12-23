import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:seoul_route/api_client.dart';

void main() {
  _registerSearchPlacesTests();
}

void _registerSearchPlacesTests() {
  test('ApiClient searchPlaces with a place in the response reads every '
      'place field', () async {
    final places = await http.runWithClient(
      () => ApiClient(
        baseUrl: 'http://x',
        token: 't',
      ).searchPlaces('가나', near: (latitude: 37.5, longitude: 127.0)),
      () => MockClient(
        (_) async => http.Response(
          '{"places":[{"name":"가나","address":"a","category":"카페",'
          '"latitude":37.5,"longitude":127.0,"distance_meters":850}]}',
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
    );

    expect(places.single.name, '가나');
    expect(places.single.address, 'a');
    expect(places.single.category, '카페');
    expect(places.single.latitude, 37.5);
    expect(places.single.longitude, 127.0);
    expect(places.single.distanceMeters, 850);
  });
}
