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
      final classifier = ActivityClassifier();
      classifier.observe('WALKING', 'HIGH', at(0));
      expect(classifier.settle(at(19)), isFalse);
      expect(classifier.current, 'unknown');
      expect(classifier.settle(at(20)), isTrue);
      expect(classifier.current, 'walk');
    },
  );

  test('ActivityClassifier observe with the confirmed activity again '
      'drops the pending candidate', () {
    final classifier = confirmed('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', at(30));
    classifier.observe('WALKING', 'MEDIUM', at(40));
    expect(classifier.settle(at(60)), isFalse);
    expect(classifier.current, 'walk');
  });

  test('ActivityClassifier observe with STILL, LOW or UNKNOWN '
      'keeps the candidate and its start time', () {
    final classifier = confirmed('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', at(30));
    classifier.observe('STILL', 'HIGH', at(40));
    classifier.observe('ON_BICYCLE', 'LOW', at(45));
    classifier.observe('UNKNOWN', 'HIGH', at(45));
    classifier.observe('IN_VEHICLE', 'HIGH', at(45));
    expect(classifier.settle(at(49)), isFalse);
    expect(classifier.settle(at(50)), isTrue);
    expect(classifier.current, 'vehicle');
  });

  // 열차가 매끄럽게 달리면 폰은 대부분 STILL 을 준다. 그동안 승강장까지 걸어온 '걷기' 가 남아 있으면 안 된다.
  test('ActivityClassifier settle with STILL lasting 2 minutes '
      'resets current to unknown', () {
    final classifier = confirmed('WALKING');
    classifier.observe('STILL', 'HIGH', at(30));
    expect(classifier.settle(at(149)), isFalse);
    expect(classifier.current, 'walk');
    expect(classifier.settle(at(150)), isTrue);
    expect(classifier.current, 'unknown');
  });

  // 열차에서 실제로 오는 순서: 걷기 확정 → IN_VEHICLE 이 잠깐 → 다시 정지가 계속.
  test('ActivityClassifier settle confirming a candidate during STILL '
      'keeps the still clock running', () {
    final classifier = confirmed('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', at(30));
    classifier.observe('STILL', 'HIGH', at(40));
    expect(classifier.settle(at(50)), isTrue);
    expect(classifier.current, 'vehicle');
    expect(classifier.settle(at(159)), isFalse);
    expect(classifier.settle(at(160)), isTrue);
    expect(classifier.current, 'unknown');
  });

  test('ActivityClassifier observe with movement during STILL '
      'restarts the still clock', () {
    final classifier = confirmed('WALKING');
    classifier.observe('STILL', 'HIGH', at(30));
    classifier.observe('WALKING', 'HIGH', at(140));
    classifier.observe('STILL', 'HIGH', at(150));
    expect(classifier.settle(at(269)), isFalse);
    expect(classifier.current, 'walk');
  });

  test('ActivityClassifier ridingView after vehicle decayed to unknown '
      'stays vehicle for 2 minutes', () {
    final classifier = confirmed('IN_VEHICLE');
    classifier.observe('STILL', 'HIGH', at(30));
    classifier.settle(at(150));
    expect(classifier.current, 'unknown');
    expect(classifier.ridingView(at(269)), 'vehicle');
    expect(classifier.ridingView(at(270)), 'unknown');
  });

  test('ActivityClassifier ridingView with walk confirmed after the decay '
      'returns walk', () {
    final classifier = confirmed('IN_VEHICLE');
    classifier.observe('STILL', 'HIGH', at(30));
    classifier.settle(at(150));
    classifier.observe('WALKING', 'HIGH', at(155));
    classifier.settle(at(175));
    expect(classifier.current, 'walk');
    expect(classifier.ridingView(at(175)), 'walk');
  });

  test('ActivityClassifier ridingView after walk decayed to unknown '
      'returns unknown', () {
    final classifier = confirmed('WALKING');
    classifier.observe('STILL', 'HIGH', at(30));
    classifier.settle(at(150));
    expect(classifier.current, 'unknown');
    expect(classifier.ridingView(at(150)), 'unknown');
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
      latitude: 37.5,
      longitude: 127.0,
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
