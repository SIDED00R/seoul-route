import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/activity_classifier.dart';
import 'package:seoul_route/models/trace_sample.dart';

// 플러그인은 판정이 바뀔 때만 이벤트를 주므로 observe 는 바뀐 순간 한 번만 부르고, settle 은 확인할 시각에 부른다.
DateTime at(int seconds) =>
    DateTime.utc(2026, 9, 15, 5).add(Duration(seconds: seconds));

/// 0초에 판정이 오고 20초에 확정된 분류기.
ActivityClassifier confirmed(String type) {
  final classifier = ActivityClassifier();
  classifier.observe(type, 'HIGH', at(0));
  classifier.settle(at(20));
  return classifier;
}

void main() {
  test(
    'ActivityClassifier settle with candidate held 20 seconds confirms it',
    () {
      final c = ActivityClassifier();
      c.observe('WALKING', 'HIGH', at(0));
      expect(c.settle(at(19)), isFalse);
      expect(c.current, 'unknown');
      expect(c.settle(at(20)), isTrue);
      expect(c.current, 'walk');
    },
  );

  test('ActivityClassifier observe with the confirmed activity again '
      'drops the pending candidate', () {
    final c = confirmed('WALKING');
    c.observe('IN_VEHICLE', 'HIGH', at(30));
    c.observe('WALKING', 'MEDIUM', at(40));
    expect(c.settle(at(60)), isFalse);
    expect(c.current, 'walk');
  });

  test('ActivityClassifier observe with STILL, LOW or UNKNOWN '
      'keeps the candidate and its start time', () {
    final c = confirmed('WALKING');
    c.observe('IN_VEHICLE', 'HIGH', at(30));
    c.observe('STILL', 'HIGH', at(40));
    c.observe('ON_BICYCLE', 'LOW', at(45));
    c.observe('UNKNOWN', 'HIGH', at(45));
    c.observe('IN_VEHICLE', 'HIGH', at(45));
    expect(c.settle(at(49)), isFalse);
    expect(c.settle(at(50)), isTrue);
    expect(c.current, 'vehicle');
  });

  // 열차가 매끄럽게 달리면 폰은 대부분 STILL 을 준다. 그동안 승강장까지 걸어온 '걷기' 가 남아 있으면 안 된다.
  test('ActivityClassifier settle with STILL lasting 2 minutes '
      'resets current to unknown', () {
    final c = confirmed('WALKING');
    c.observe('STILL', 'HIGH', at(30));
    expect(c.settle(at(149)), isFalse);
    expect(c.current, 'walk');
    expect(c.settle(at(150)), isTrue);
    expect(c.current, 'unknown');
  });

  // 열차에서 실제로 오는 순서: 걷기 확정 → IN_VEHICLE 이 잠깐 → 다시 정지가 계속.
  test('ActivityClassifier settle confirming a candidate during STILL '
      'keeps the still clock running', () {
    final c = confirmed('WALKING');
    c.observe('IN_VEHICLE', 'HIGH', at(30));
    c.observe('STILL', 'HIGH', at(40));
    expect(c.settle(at(50)), isTrue);
    expect(c.current, 'vehicle');
    expect(c.settle(at(159)), isFalse);
    expect(c.settle(at(160)), isTrue);
    expect(c.current, 'unknown');
  });

  test('ActivityClassifier observe with movement during STILL '
      'restarts the still clock', () {
    final c = confirmed('WALKING');
    c.observe('STILL', 'HIGH', at(30));
    c.observe('WALKING', 'HIGH', at(140));
    c.observe('STILL', 'HIGH', at(150));
    expect(c.settle(at(269)), isFalse);
    expect(c.current, 'walk');
  });

  test('ActivityClassifier ridingView after vehicle decayed to unknown '
      'stays vehicle for 2 minutes', () {
    final c = confirmed('IN_VEHICLE');
    c.observe('STILL', 'HIGH', at(30));
    c.settle(at(150));
    expect(c.current, 'unknown');
    expect(c.ridingView(at(269)), 'vehicle');
    expect(c.ridingView(at(270)), 'unknown');
  });

  test('ActivityClassifier ridingView with walk confirmed after the decay '
      'returns walk', () {
    final c = confirmed('IN_VEHICLE');
    c.observe('STILL', 'HIGH', at(30));
    c.settle(at(150));
    c.observe('WALKING', 'HIGH', at(155));
    c.settle(at(175));
    expect(c.current, 'walk');
    expect(c.ridingView(at(175)), 'walk');
  });

  test('ActivityClassifier ridingView after walk decayed to unknown '
      'returns unknown', () {
    final c = confirmed('WALKING');
    c.observe('STILL', 'HIGH', at(30));
    c.settle(at(150));
    expect(c.current, 'unknown');
    expect(c.ridingView(at(150)), 'unknown');
  });

  test('ActivityClassifier mismatch by leg mode and activity '
      'returns true only for conflicting pairs', () {
    expect(ActivityClassifier.mismatch('transit', 'walk'), isFalse);
    expect(ActivityClassifier.mismatch('walk', 'walk'), isFalse);
    expect(ActivityClassifier.mismatch('walk', 'vehicle'), isTrue);
    expect(ActivityClassifier.mismatch('walk', 'bicycle'), isTrue);
    expect(ActivityClassifier.mismatch('bicycle', 'walk'), isTrue);
    expect(ActivityClassifier.mismatch('transit', 'vehicle'), isFalse);
    expect(ActivityClassifier.mismatch('walk', 'unknown'), isFalse);
  });

  test('TraceSample toJson without activity fields omits their keys', () {
    final sample = TraceSample(
      timestamp: DateTime.utc(2026, 9, 15),
      lat: 37.5,
      lon: 127.0,
      accuracyMeters: 5,
      mode: 'walk',
    );
    expect(sample.toJson(), {
      'timestamp': '2026-09-15T00:00:00.000Z',
      'latitude': 37.5,
      'longitude': 127.0,
      'accuracy_meters': 5.0,
      'mode': 'walk',
    });
  });

  test('TraceSample toJson with activity fields writes the server keys', () {
    final sample = TraceSample(
      timestamp: DateTime.utc(2026, 9, 15),
      lat: 37.5,
      lon: 127.0,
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
