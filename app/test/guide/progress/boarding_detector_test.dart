import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/progress/boarding_detector.dart';

// 합성 좌표. 다음 지하철 구간 경로선은 위도 37.5 를 따라 동쪽으로 뻗고 탑승역은 경도 127.0 이다.
// 위도 37.5 에서 경도 0.001도 ≈ 88m.
const _latitude = 37.5, _boardLongitude = 127.0;
const _metersPerLongitude = 88220.0;

final _start = DateTime(2026, 11, 28, 12);

class _Feed {
  final detector = BoardingDetector();

  /// seconds 초에 탑승역에서 경로선을 따라 alongMeters, 경로선 옆으로 lineMeters 떨어진 표본.
  bool updateAt(
    int seconds,
    double alongMeters, {
    double lineMeters = 0,
    double accuracyMeters = 15,
  }) => detector.update(
    latitude: _latitude + lineMeters / 111195,
    longitude: _boardLongitude + alongMeters / _metersPerLongitude,
    accuracyMeters: accuracyMeters,
    at: _start.add(Duration(seconds: seconds)),
    lineMeters: lineMeters,
    alongMeters: alongMeters,
  );
}

void main() {
  _registerSpeedTests();
  _registerFilterTests();
  _registerReferenceTests();
}

void _registerSpeedTests() {
  test('BoardingDetector update with train-speed samples past the boarding '
      'station returns true on the second', () {
    final feed = _Feed();
    expect(feed.updateAt(0, 30, lineMeters: 40), isFalse); // 승강장 — 탑승역을 지나지 않았다
    expect(feed.updateAt(600, 30, lineMeters: 40), isFalse);
    expect(feed.updateAt(710, 1400, lineMeters: 20), isFalse);
    expect(feed.updateAt(712, 1400, lineMeters: 20), isTrue);
  });

  test('BoardingDetector update with walking-speed samples past the boarding '
      'station returns false', () {
    final feed = _Feed();
    // 경로선 바로 위 길을 1.4m/s 로 걸어 탑승역 400m 를 지난다.
    expect(feed.updateAt(0, 390, lineMeters: 10, accuracyMeters: 5), isFalse);
    expect(feed.updateAt(10, 404, lineMeters: 10, accuracyMeters: 5), isFalse);
    expect(feed.updateAt(300, 810, lineMeters: 10, accuracyMeters: 5), isFalse);
    expect(
      feed.updateAt(302, 812.8, lineMeters: 10, accuracyMeters: 5),
      isFalse,
    );
  });
}

void _registerFilterTests() {
  test('BoardingDetector update with samples over 100m from the line '
      'returns false', () {
    final feed = _Feed();
    expect(feed.updateAt(0, 0), isFalse);
    expect(feed.updateAt(120, 1400, lineMeters: 101), isFalse);
    expect(feed.updateAt(122, 1400, lineMeters: 101), isFalse);
  });

  test('BoardingDetector update with accuracy over 50m '
      'neither counts nor moves the reference', () {
    final feed = _Feed();
    expect(feed.updateAt(0, 0), isFalse);
    expect(feed.updateAt(100, 30, accuracyMeters: 51), isFalse); // 기준점을 옮기지 않는다
    expect(feed.updateAt(120, 1400, accuracyMeters: 51), isFalse);
    expect(feed.updateAt(122, 1400, accuracyMeters: 51), isFalse);
    expect(feed.updateAt(124, 1400), isFalse);
    expect(feed.updateAt(126, 1400), isTrue);
  });
}

void _registerReferenceTests() {
  test('BoardingDetector update with the first sample already past the station '
      'uses it as the reference', () {
    final feed = _Feed();
    expect(feed.updateAt(0, 1400), isFalse);
    expect(feed.updateAt(30, 1400), isFalse); // 다음 역 정차
    expect(feed.updateAt(120, 2600), isFalse);
    expect(feed.updateAt(122, 2600), isTrue);
  });

  test('BoardingDetector reset clears the count and the reference', () {
    final feed = _Feed();
    expect(feed.updateAt(0, 0), isFalse);
    expect(feed.updateAt(120, 1400), isFalse);
    feed.detector.reset();
    expect(feed.updateAt(122, 1400), isFalse);
    expect(feed.updateAt(124, 1400), isFalse);
  });
}
