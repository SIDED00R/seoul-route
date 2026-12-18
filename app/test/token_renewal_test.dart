import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:seoul_route/api/client.dart';

import 'settings_test.dart' show MemoryTokenStorage;

Future<void> _getMe(MemoryTokenStorage storage, Map<String, String> headers) =>
    http.runWithClient(
      () => ApiClient(
        baseUrl: 'http://server',
        token: 'OLD',
        tokenStorage: storage,
      ).me(),
      () => MockClient(
        (_) async => http.Response('{"user_id":"u"}', 200, headers: headers),
      ),
    );

void main() {
  test(
    'ApiClient response with a renewed token header stores the new token',
    () async {
      final storage = MemoryTokenStorage()..token = 'OLD';
      await _getMe(storage, {'renewed-token': 'NEW'});

      expect(storage.token, 'NEW');
    },
  );

  test(
    'ApiClient response without a renewed token header keeps the stored token',
    () async {
      final storage = MemoryTokenStorage()..token = 'OLD';
      await _getMe(storage, {});

      expect(storage.token, 'OLD');
    },
  );
}
