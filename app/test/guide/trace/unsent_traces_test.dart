import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/guide/trace/trace_sample.dart';
import 'package:seoul_route/guide/trace/unsent_traces.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../support/guide_lifecycle_fixture.dart';

const _unsent = UnsentTraces();

void main() {
  useGuideFixture();

  _registerOfflineGuideTests();
  _registerKeptOnFailureTests();
  _registerDiedWhileClosingTests();
  _registerRefusedTests();
  _registerAccountTests();
}

/// 09:00:00 부터 5초 간격 표본 count 개.
List<TraceSample> _makeSamples(int count) => [
  for (var i = 0; i < count; i++)
    TraceSample(
      timestamp: DateTime(2026, 9, 20, 9, 0, 5 * i),
      latitude: 37.55,
      longitude: 126.97,
      accuracyMeters: 5,
      mode: 'walk',
      pressureHpa: 1013.2,
    ),
];

void _registerOfflineGuideTests() {
  test('GuideSession started and ended without a connection sends its samples '
      'once the server is back', () async {
    api.isOffline = true;
    final session = await startSession(oneLeg);
    await pushStampedAtDestination(2);
    final result = await session.end();
    await _unsent.send(api); // 아직 닿지 않는다
    api.isOffline = false;
    await _unsent.send(api);
    await _unsent.send(api); // 남은 것이 없다

    expect(result, isNull);
    expect(session.ended, isTrue);
    expect(api.uploaded.map((sample) => sample.timestamp.toLocal()), [
      DateTime(2026, 9, 20, 9, 4, 0),
      DateTime(2026, 9, 20, 9, 4, 5),
    ]);
    expect(api.ended, ['T1']);
  });

  test('UnsentTraces send keeps every field of the samples', () async {
    final samples = _makeSamples(2);
    await _unsent.save(api, null, samples);
    await _unsent.send(api);

    expect(
      api.uploaded.map((sample) => sample.toJson()),
      samples.map((sample) => sample.toJson()),
    );
  });
}

void _registerKeptOnFailureTests() {
  test('UnsentTraces send that fails midway sends only the rest to the same '
      'trip the next time', () async {
    final samples = _makeSamples(1500);
    await _unsent.save(api, null, samples);
    api.onUpload = (_) {
      if (api.uploaded.isNotEmpty) throw ApiException(503, '서버 없음');
    };
    await _unsent.send(api);
    api.onUpload = null;
    await _unsent.send(api);

    expect(
      api.uploaded.map((sample) => sample.timestamp.toLocal()),
      samples.map((sample) => sample.timestamp),
    );
    expect(api.startCalls, 1);
    expect(api.ended, ['T1']);
  });

  test('UnsentTraces send closes a trip whose samples were all sent', () async {
    api.endFails = true;
    final session = await startSession(oneLeg);
    await pushStampedAtDestination(1);
    await session.end();
    api.endFails = false;
    await _unsent.send(api);

    expect(api.uploaded.length, 1);
    expect(api.startCalls, 1);
    expect(api.ended, ['T1', 'T1']);
  });
}

void _registerDiedWhileClosingTests() {
  test('UnsentTraces send that dies while closing the trip does not send the '
      'samples again', () async {
    await _unsent.save(api, null, _makeSamples(2));
    final preferences = await SharedPreferences.getInstance();
    final key = preferences.getKeys().single;
    late String leftWhenDied;
    api.onEnd = () => leftWhenDied = preferences.getString(key)!;
    await _unsent.send(api);
    api.onEnd = null;
    await preferences.setString(key, leftWhenDied);
    await _unsent.send(api);

    expect(api.uploaded.length, 2);
    expect(api.startCalls, 1);
  });
}

void _registerRefusedTests() {
  test('UnsentTraces send drops samples of a trip the server does not know and '
      'goes on to the next guide', () async {
    await _unsent.save(api, '없는 trip', _makeSamples(1));
    await _unsent.save(api, null, _makeSamples(2));
    api.onUpload = (tripId) {
      if (tripId == '없는 trip') throw ApiException(404, 'trip 없음');
    };
    await _unsent.send(api);
    api.onUpload = null;
    await _unsent.send(api);

    expect(api.uploaded.length, 2);
  });

  test('UnsentTraces send with an unreadable record drops it and sends the '
      'next one', () async {
    final preferences = await SharedPreferences.getInstance();
    await preferences.setString('unsent_trace:0', '{"samples":[{"ts":1}]}');
    await _unsent.save(api, null, _makeSamples(2));
    await _unsent.send(api);

    expect(api.uploaded.length, 2);
    expect(preferences.getKeys(), isEmpty);
  });
}

/// 계정이 sub 인 JWT. issuedAt 이 다르면 같은 계정이 다시 로그인해 받은 다른 토큰이다.
String _makeToken(String sub, {int issuedAt = 0}) {
  final payload = base64Url.encode(
    utf8.encode(jsonEncode({'sub': sub, 'iat': issuedAt})),
  );
  return 'header.${payload.replaceAll('=', '')}.signature';
}

void _registerAccountTests() {
  test('UnsentTraces send with another account drops the samples', () async {
    final first = LifecycleApi(token: _makeToken('first'));
    final second = LifecycleApi(token: _makeToken('second'));
    await _unsent.save(first, null, _makeSamples(2));
    await _unsent.send(second);
    await _unsent.send(first);

    expect(second.uploaded, isEmpty);
    expect(first.uploaded, isEmpty);
  });

  test('UnsentTraces send after the same account logs in again sends the '
      'samples', () async {
    final before = LifecycleApi(token: _makeToken('first'));
    final after = LifecycleApi(token: _makeToken('first', issuedAt: 1));
    await _unsent.save(before, null, _makeSamples(2));
    await _unsent.send(after);

    expect(after.uploaded.length, 2);
  });
}
