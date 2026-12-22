import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/activity_classifier.dart';
import 'package:seoul_route/guide/trace_sample.dart';

// 플러그인은 판정이 바뀔 때만 이벤트를 주므로 observe 는 바뀐 순간 한 번만 부르고, settle 은 확인할 시각에 부른다.
DateTime makeTime(int seconds) =>
    DateTime.utc(2026, 9, 15, 5).add(Duration(seconds: seconds));

/// 0초에 판정이 오고 20초에 확정된 분류기.
ActivityClassifier createConfirmedClassifier(String type) {
  final classifier = ActivityClassifier();
  classifier.observe(type, 'HIGH', makeTime(0));
  classifier.settle(makeTime(20));
  return classifier;
}

void main() {
  _registerConfirmationTests();
  _registerStillDecayTests();
  _registerRidingActivityTests();
  _registerMismatchTests();
  _registerTraceSampleJsonTests();
}

void _registerConfirmationTests() {
  test(
    'ActivityClassifier settle with candidate held 20 seconds confirms it',
    () {
      final classifier = ActivityClassifier();
      classifier.observe('WALKING', 'HIGH', makeTime(0));
      expect(classifier.settle(makeTime(19)), isFalse);
      expect(classifier.current, 'unknown');
      expect(classifier.settle(makeTime(20)), isTrue);
      expect(classifier.current, 'walk');
    },
  );

  test('ActivityClassifier observe with the confirmed activity again '
      'drops the pending candidate', () {
    final classifier = createConfirmedClassifier('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', makeTime(30));
    classifier.observe('WALKING', 'MEDIUM', makeTime(40));
    expect(classifier.settle(makeTime(60)), isFalse);
    expect(classifier.current, 'walk');
  });

  test('ActivityClassifier observe with STILL, LOW or UNKNOWN '
      'keeps the candidate and its start time', () {
    final classifier = createConfirmedClassifier('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', makeTime(30));
    classifier.observe('STILL', 'HIGH', makeTime(40));
    classifier.observe('ON_BICYCLE', 'LOW', makeTime(45));
    classifier.observe('UNKNOWN', 'HIGH', makeTime(45));
    classifier.observe('IN_VEHICLE', 'HIGH', makeTime(45));
    expect(classifier.settle(makeTime(49)), isFalse);
    expect(classifier.settle(makeTime(50)), isTrue);
    expect(classifier.current, 'vehicle');
  });
}

void _registerStillDecayTests() {
  // 열차가 매끄럽게 달리면 폰은 대부분 STILL 을 준다. 그동안 승강장까지 걸어온 '걷기' 가 남아 있으면 안 된다.
  test('ActivityClassifier settle with STILL lasting 2 minutes '
      'resets current to unknown', () {
    final classifier = createConfirmedClassifier('WALKING');
    classifier.observe('STILL', 'HIGH', makeTime(30));
    expect(classifier.settle(makeTime(149)), isFalse);
    expect(classifier.current, 'walk');
    expect(classifier.settle(makeTime(150)), isTrue);
    expect(classifier.current, 'unknown');
  });

  // 열차에서 실제로 오는 순서: 걷기 확정 → IN_VEHICLE 이 잠깐 → 다시 정지가 계속.
  test('ActivityClassifier settle confirming a candidate during STILL '
      'keeps the still clock running', () {
    final classifier = createConfirmedClassifier('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', makeTime(30));
    classifier.observe('STILL', 'HIGH', makeTime(40));
    expect(classifier.settle(makeTime(50)), isTrue);
    expect(classifier.current, 'vehicle');
    expect(classifier.settle(makeTime(159)), isFalse);
    expect(classifier.settle(makeTime(160)), isTrue);
    expect(classifier.current, 'unknown');
  });

  test('ActivityClassifier observe with movement during STILL '
      'restarts the still clock', () {
    final classifier = createConfirmedClassifier('WALKING');
    classifier.observe('STILL', 'HIGH', makeTime(30));
    classifier.observe('WALKING', 'HIGH', makeTime(140));
    classifier.observe('STILL', 'HIGH', makeTime(150));
    expect(classifier.settle(makeTime(269)), isFalse);
    expect(classifier.current, 'walk');
  });
}

void _registerRidingActivityTests() {
  test('ActivityClassifier resolveRidingActivity after vehicle decayed to '
      'unknown stays vehicle for 2 minutes', () {
    final classifier = createConfirmedClassifier('IN_VEHICLE');
    classifier.observe('STILL', 'HIGH', makeTime(30));
    classifier.settle(makeTime(150));
    expect(classifier.current, 'unknown');
    expect(classifier.resolveRidingActivity(makeTime(269)), 'vehicle');
    expect(classifier.resolveRidingActivity(makeTime(270)), 'unknown');
  });

  test('ActivityClassifier resolveRidingActivity with walk confirmed after '
      'the decay returns walk', () {
    final classifier = createConfirmedClassifier('IN_VEHICLE');
    classifier.observe('STILL', 'HIGH', makeTime(30));
    classifier.settle(makeTime(150));
    classifier.observe('WALKING', 'HIGH', makeTime(155));
    classifier.settle(makeTime(175));
    expect(classifier.current, 'walk');
    expect(classifier.resolveRidingActivity(makeTime(175)), 'walk');
  });

  test('ActivityClassifier resolveRidingActivity after walk decayed to unknown '
      'returns unknown', () {
    final classifier = createConfirmedClassifier('WALKING');
    classifier.observe('STILL', 'HIGH', makeTime(30));
    classifier.settle(makeTime(150));
    expect(classifier.current, 'unknown');
    expect(classifier.resolveRidingActivity(makeTime(150)), 'unknown');
  });
}

void _registerMismatchTests() {
  test('ActivityClassifier isMismatch by leg mode and activity '
      'returns true only for conflicting pairs', () {
    expect(ActivityClassifier.isMismatch('transit', 'walk'), isFalse);
    expect(ActivityClassifier.isMismatch('walk', 'walk'), isFalse);
    expect(ActivityClassifier.isMismatch('walk', 'vehicle'), isTrue);
    expect(ActivityClassifier.isMismatch('walk', 'bicycle'), isTrue);
    expect(ActivityClassifier.isMismatch('bicycle', 'walk'), isTrue);
    expect(ActivityClassifier.isMismatch('transit', 'vehicle'), isFalse);
    expect(ActivityClassifier.isMismatch('walk', 'unknown'), isFalse);
  });
}

void _registerTraceSampleJsonTests() {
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
