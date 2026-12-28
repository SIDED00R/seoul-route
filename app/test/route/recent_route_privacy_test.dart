import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/place/place.dart';
import 'package:seoul_route/route/plan_request.dart';

void main() {
  test(
    'ApiClient saveRecentRoute with building times leaves them out',
    () async {
      Object? body;
      const request = PlanRequest(
        origin: Place(
          name: 'A',
          address: '',
          latitude: 37.55,
          longitude: 126.97,
        ),
        destination: Place(
          name: 'B',
          address: '',
          latitude: 37.5,
          longitude: 127.03,
        ),
        bikeLimitMinutes: 60,
        originBuildingSeconds: 180,
        destinationBuildingSeconds: 90,
      );

      await http.runWithClient(
        () => ApiClient(
          baseUrl: 'http://server',
          token: 't',
        ).saveRecentRoute(request),
        () => MockClient((sent) async {
          body = jsonDecode(sent.body);
          return http.Response('{}', 200);
        }),
      );

      expect(body, {
        'origin': {'latitude': 37.55, 'longitude': 126.97, 'name': 'A'},
        'destination': {'latitude': 37.5, 'longitude': 127.03, 'name': 'B'},
        'bike_limit_minutes': 60,
      });
    },
  );
}
