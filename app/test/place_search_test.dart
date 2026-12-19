import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/auth/login_expired_message.dart';
import 'package:seoul_route/place/place_search_screen.dart';

void main() {
  _registerSearchPlacesTests();
  _registerLoginExpiredTests();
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

void _registerLoginExpiredTests() {
  testWidgets('PlaceSearchScreen search answered with 401 shows the login '
      'expired message', (tester) async {
    await http.runWithClient(
      () async {
        await tester.pumpWidget(
          MaterialApp(
            home: PlaceSearchScreen(
              api: ApiClient(baseUrl: 'http://x', token: 't'),
              title: '장소 검색',
              locate: () async => null,
            ),
          ),
        );
        await tester.enterText(find.byType(TextField), '가나');
        // 입력 뒤 400ms 가 지나야 검색을 보낸다.
        await tester.pump(const Duration(milliseconds: 400));
        await tester.pumpAndSettle();
      },
      () => MockClient(
        (_) async => http.Response(
          '{"error":"토큰 무효"}',
          401,
          headers: {'content-type': 'application/json; charset=utf-8'},
        ),
      ),
    );

    expect(find.text(loginExpiredMessage), findsOneWidget);
  });
}
