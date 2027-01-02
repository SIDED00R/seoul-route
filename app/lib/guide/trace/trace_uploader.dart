import 'dart:async';

import 'package:flutter/foundation.dart';

import '../../api_client.dart';
import 'trace_sample.dart';

/// 안내 한 번의 위치 샘플을 모아 interval 마다 서버 trip 에 올린다. trip 은 처음 보낼 때 연다. 실패한 샘플은 버리지 않고 다음
/// 것과 합쳐 다시 보낸다(서버가 (trip, timestamp) 중복을 무시하므로 같은 샘플이 두 번 가도 된다).
class TraceUploader {
  TraceUploader({
    required this.api,
    this._tripId,
    List<TraceSample> pending = const [],
    this.onTripOpened,
    this.interval = const Duration(seconds: 30),
  }) {
    _pending.addAll(pending);
  }

  // 샘플 사이 최소 간격. 화면은 더 자주 위치를 받지만 서버에 올리는 표본은 5초 간격을 지킨다 —
  // 서버 speed 패키지의 연속 쌍 간격과 표본 수 기준이 그 간격을 전제한다(docs/speed-learning.md).
  static const _minGap = Duration(seconds: 5);

  final ApiClient api;
  final Duration interval;

  /// 새 trip 을 열었을 때 부른다.
  final VoidCallback? onTripOpened;

  /// 샘플을 올리는 서버 trip. 아직 열지 않았으면 null.
  String? get tripId => _tripId;
  String? _tripId;

  final List<TraceSample> _pending = []; // 보내는 중인 것도 답을 받을 때까지 들어 있다
  Timer? _timer;
  bool _sending = false;
  bool _isHandedOver = false; // finish 가 남은 샘플을 부른 쪽에 넘기고 끝났다
  int uploadedCount = 0;
  int failureCount = 0;

  /// 마지막 요청이 실패한 이유. 그 뒤에 성공했으면 null.
  Object? lastError;

  List<TraceSample> get pending => List.unmodifiable(_pending);
  int get pendingCount => _pending.length;

  void start() {
    _timer ??= Timer.periodic(interval, (_) => _send());
  }

  DateTime? _lastTimestamp;

  void add(TraceSample sample) {
    final last = _lastTimestamp;
    if (last != null && sample.timestamp.difference(last) < _minGap) return;
    _lastTimestamp = sample.timestamp;
    _pending.add(sample);
  }

  // 한 요청 상한. 서버 httpapi 패키지의 업로드 샘플 상한과 같은 값 — 넘기면 400 이다.
  static const _maxPerRequest = 1000;

  Future<void> _send() async {
    if (_sending || _pending.isEmpty) return;
    _sending = true;
    final batch = _pending.take(_maxPerRequest).toList();
    try {
      await _upload(batch);
      _pending.removeRange(0, batch.length);
      uploadedCount += batch.length;
      lastError = null;
    } catch (e) {
      failureCount++;
      lastError = e;
    } finally {
      _sending = false;
    }
  }

  Future<void> _upload(List<TraceSample> batch) async {
    try {
      await api.uploadTraces(_tripId ?? await _openTrip(), batch);
    } on ApiException catch (e) {
      if (e.status != 409) rethrow;
      // 오래 끊겨 있는 동안 서버가 조용한 trip 을 닫았다(backend speed.StaleAfter). 남은 샘플은 새 trip 으로 보낸다.
      await api.uploadTraces(await _openTrip(), batch);
    }
  }

  Future<String> _openTrip() async {
    final tripId = await api.startTrip();
    // 넘긴 샘플은 부른 쪽이 다른 trip 으로 보낸다. 여기에도 올리면 두 번 학습된다.
    if (_isHandedOver) throw StateError('샘플을 넘긴 뒤에 열린 trip');
    _tripId = tripId;
    onTripOpened?.call();
    return tripId;
  }

  /// 남은 샘플을 줄어드는 동안 계속 보낸다(요청당 _maxPerRequest). 실패하면 남긴 채 돌아온다.
  Future<void> flush() async {
    dispose();
    while (_sending) {
      await Future.delayed(const Duration(milliseconds: 100));
    }
    // 기다린 요청이 실패했다. 바로 다시 보내도 그만큼 더 기다릴 뿐이다.
    if (lastError != null) return;
    while (_pending.isNotEmpty) {
      final before = _pending.length;
      await _send();
      if (_pending.length >= before) return;
    }
  }

  /// 남은 샘플을 모두 보내고 trip 을 닫는다. 종료 응답을 돌려주고, 보낸 샘플이 없어 닫을 trip 이 없으면 빈 응답을, 다 하지 못했으면
  /// null 을 돌려준다. 마지막 요청이 실패한 채면 서버를 기다리지 않고 바로 null 이다.
  Future<Map<String, dynamic>?> finish() async {
    dispose();
    if (lastError != null) {
      _isHandedOver = true;
      return null;
    }
    await flush();
    if (_pending.isNotEmpty) return null;
    final tripId = _tripId;
    if (tripId == null) return const {};
    try {
      return await api.endTrip(tripId);
    } catch (e) {
      // 409 = 서버가 이미 이 trip 을 닫고 학습까지 반영한 상태(앞선 종료 요청의 응답만 잃은 경우). 완료로 본다.
      if (e is ApiException && e.status == 409) return const {};
      lastError = e;
      return null;
    }
  }

  void dispose() {
    _timer?.cancel();
    _timer = null;
  }
}
