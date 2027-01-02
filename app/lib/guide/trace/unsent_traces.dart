import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../api_client.dart';
import 'trace_sample.dart';
import 'trace_uploader.dart';

/// 서버에 닿지 못한 채 끝난 안내의 이동 기록. 폰에 두었다가 다음에 앱을 열었을 때 보낸다.
class UnsentTraces {
  const UnsentTraces();

  static const _keyPrefix = 'unsent_trace:';
  static bool _isSending = false;

  /// 안내 하나의 못 보낸 표본을 남긴다. tripId 는 서버에 이미 연 trip 이고, 표본 없이 닫지만 못 한 trip 도 남긴다.
  Future<void> save(String? tripId, List<TraceSample> samples) async {
    try {
      final key = '$_keyPrefix${DateTime.now().microsecondsSinceEpoch}';
      _write(await SharedPreferences.getInstance(), key, tripId, samples);
    } catch (e) {
      // 남기지 못해도 안내는 끝낸다. 이번 이동이 속도 학습에서 빠질 뿐이다
      if (kDebugMode) debugPrint('unsent trace save failed: $e');
    }
  }

  /// 남아 있는 것을 오래된 것부터 보내고 지운다. 서버에 닿지 못하면 멈추고 남은 것은 다음에 보낸다.
  Future<void> send(ApiClient api) async {
    if (_isSending) return;
    _isSending = true;
    try {
      final preferences = await SharedPreferences.getInstance();
      final keys = preferences.getKeys().where(
        (key) => key.startsWith(_keyPrefix),
      );
      for (final key in keys.toList()..sort()) {
        if (!await _sendOne(api, preferences, key)) return;
      }
    } catch (e) {
      if (kDebugMode) debugPrint('unsent trace send failed: $e');
    } finally {
      _isSending = false;
    }
  }

  /// 하나를 보낸다. 서버에 닿지 못했으면 아직 못 보낸 것만 남기고 false.
  Future<bool> _sendOne(
    ApiClient api,
    SharedPreferences preferences,
    String key,
  ) async {
    final saved =
        jsonDecode(preferences.getString(key)!) as Map<String, dynamic>;
    final samples = [
      for (final sample in saved['samples'] as List<dynamic>)
        TraceSample.fromJson(sample as Map<String, dynamic>),
    ];
    late final TraceUploader uploader;
    uploader = TraceUploader(
      api: api,
      tripId: saved['trip_id'] as String?,
      pending: samples,
      // 새로 연 trip 을 바로 적어 둔다. 보내는 중에 앱이 죽어도 다음에 같은 trip 으로 보내 표본이 겹치지 않는다.
      onTripOpened: () => _write(preferences, key, uploader.tripId, samples),
    );
    if (await uploader.finish() == null && !_isRefused(uploader.lastError)) {
      _write(preferences, key, uploader.tripId, uploader.pending);
      return false;
    }
    await preferences.remove(key);
    return true;
  }

  /// 다시 보내도 받지 않을 기록인지. 404 는 다른 계정이나 다른 서버의 trip 이다.
  static bool _isRefused(Object? error) =>
      error is ApiException && (error.status == 400 || error.status == 404);

  void _write(
    SharedPreferences preferences,
    String key,
    String? tripId,
    List<TraceSample> samples,
  ) => unawaited(
    preferences.setString(
      key,
      jsonEncode({
        'trip_id': ?tripId,
        'samples': [for (final sample in samples) sample.toJson()],
      }),
    ),
  );
}
