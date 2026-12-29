import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/guide/trace/trace_sample.dart';
import 'package:seoul_route/guide/trace/trace_uploader.dart';

/// 처음 failFirst 번은 실패하는 서버. 받은 배치를 기록한다.
class FlakyApi extends ApiClient {
  FlakyApi({this.failFirst = 0, this.failStatus = 500})
    : super(baseUrl: 'http://x', token: 't');

  int failFirst;
  final int failStatus;
  final List<List<TraceSample>> batches = [];

  @override
  Future<void> uploadTraces(String tripId, List<TraceSample> samples) async {
    await Future.delayed(const Duration(milliseconds: 10));
    if (failFirst > 0) {
      failFirst--;
      throw ApiException(failStatus, failStatus == 409 ? '종료된 trip' : '저장 실패');
    }
    batches.add(List.of(samples));
  }
}

/// 09:00:00 에서 seconds 초 뒤의 표본.
TraceSample makeSampleAt(int seconds) => TraceSample(
  timestamp: DateTime.utc(2026, 9, 13, 9, 0, seconds),
  latitude: 37.55,
  longitude: 126.97,
  accuracyMeters: 5,
  mode: 'walk',
);

/// 5초 간격 표본 count 개를 from 번째부터 넣는다.
void addEveryFiveSeconds(TraceUploader uploader, int count, {int from = 0}) {
  for (var i = from; i < from + count; i++) {
    uploader.add(makeSampleAt(i * 5));
  }
}

void main() {
  _registerSampleSpacingTests();
  _registerFailedBatchResendTests();
  _registerFailedFlushTests();
  _registerLargeFlushTests();
  _registerClosedTripTests();
  _registerAddDuringUploadTests();
  _registerTraceSampleJsonTests();
}

void _registerSampleSpacingTests() {
  test(
    'TraceUploader add with samples closer than 5 seconds drops them',
    () async {
      final api = FlakyApi();
      final uploader = TraceUploader(api: api, tripId: 'T');
      uploader.add(makeSampleAt(0));
      uploader.add(makeSampleAt(2));
      uploader.add(makeSampleAt(4));
      uploader.add(makeSampleAt(5));
      uploader.add(makeSampleAt(6));
      uploader.add(makeSampleAt(10));
      await uploader.flush();

      expect(api.batches.single.map((sample) => sample.timestamp), [
        DateTime.utc(2026, 9, 13, 9),
        DateTime.utc(2026, 9, 13, 9, 0, 5),
        DateTime.utc(2026, 9, 13, 9, 0, 10),
      ]);
      uploader.dispose();
    },
  );
}

void _registerFailedBatchResendTests() {
  test('TraceUploader after a failed upload resends it with the new sample on '
      'the next interval', () async {
    final api = FlakyApi(failFirst: 1);
    final uploader = TraceUploader(
      api: api,
      tripId: 'T',
      interval: const Duration(milliseconds: 200),
    )..start();
    addEveryFiveSeconds(uploader, 3);
    await Future.delayed(const Duration(milliseconds: 300)); // 첫 전송 실패
    expect(uploader.failureCount, 1);
    uploader.add(makeSampleAt(15));
    await Future.delayed(const Duration(milliseconds: 200)); // 다음 주기

    expect(api.batches.single.map((sample) => sample.timestamp), [
      DateTime.utc(2026, 9, 13, 9),
      DateTime.utc(2026, 9, 13, 9, 0, 5),
      DateTime.utc(2026, 9, 13, 9, 0, 10),
      DateTime.utc(2026, 9, 13, 9, 0, 15),
    ]);
    expect(uploader.failureCount, 1);
    expect(uploader.uploadedCount, 4);
    expect(uploader.pendingCount, 0);
    uploader.dispose();
  });
}

void _registerFailedFlushTests() {
  test(
    'TraceUploader flush after a failed flush sends the kept samples',
    () async {
      final api = FlakyApi(failFirst: 1);
      final uploader = TraceUploader(api: api, tripId: 'T');
      addEveryFiveSeconds(uploader, 2);
      await uploader.flush();
      await uploader.flush();

      expect(api.batches.single.length, 2);
      expect(uploader.pendingCount, 0);
    },
  );
}

void _registerLargeFlushTests() {
  test('TraceUploader flush with 1500 samples sends 1000 then 500', () async {
    final api = FlakyApi();
    final uploader = TraceUploader(api: api, tripId: 'T');
    addEveryFiveSeconds(uploader, 1500);
    await uploader.flush();

    expect(api.batches.map((batch) => batch.length), [1000, 500]);
    expect(api.batches.first.first.timestamp, DateTime.utc(2026, 9, 13, 9));
    expect(
      api.batches.last.first.timestamp,
      DateTime.utc(2026, 9, 13, 10, 23, 20),
    );
    expect(uploader.pendingCount, 0);
    expect(uploader.uploadedCount, 1500);
  });
}

void _registerClosedTripTests() {
  test('TraceUploader flush when the trip is already closed with 409 drops '
      'the queue without counting a failure', () async {
    final api = FlakyApi(failFirst: 1, failStatus: 409);
    final uploader = TraceUploader(api: api, tripId: 'T');
    addEveryFiveSeconds(uploader, 2);
    await uploader.flush();

    expect(uploader.pendingCount, 0);
    expect(uploader.failureCount, 0);
    expect(api.batches, isEmpty);
  });
}

void _registerAddDuringUploadTests() {
  test('TraceUploader add during an upload keeps the sample for the next '
      'batch', () async {
    final api = FlakyApi();
    final uploader = TraceUploader(api: api, tripId: 'T');
    addEveryFiveSeconds(uploader, 2);
    final flushed = uploader.flush(); // 전송 시작(10ms)
    uploader.add(makeSampleAt(10)); // 전송 중 도착
    await flushed;

    expect(api.batches.length, 2);
    expect(
      api.batches.last.single.timestamp,
      DateTime.utc(2026, 9, 13, 9, 0, 10),
    );
  });
}

void _registerTraceSampleJsonTests() {
  test('TraceSample toJson with activity fields writes the server keys', () {
    final sample = TraceSample(
      timestamp: DateTime.utc(2026, 9, 15),
      latitude: 37.5,
      longitude: 127.0,
      accuracyMeters: 5,
      mode: 'walk',
      activity: 'vehicle',
      activityRaw: 'IN_VEHICLE',
      activityConfidence: 'HIGH',
    );
    expect(sample.toJson(), {
      'timestamp': '2026-09-15T00:00:00.000Z',
      'latitude': 37.5,
      'longitude': 127.0,
      'accuracy_meters': 5.0,
      'mode': 'walk',
      'activity': 'vehicle',
      'activity_raw': 'IN_VEHICLE',
      'activity_confidence': 'HIGH',
    });
  });
}
