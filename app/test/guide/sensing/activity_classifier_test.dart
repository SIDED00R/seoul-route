import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/sensing/activity_classifier.dart';

// 플러그인은 판정이 바뀔 때만 이벤트를 주므로 observe 는 바뀐 순간 한 번만 부르고, settle 은 확인할 시각에 부른다.
DateTime _makeTime(int seconds) =>
    DateTime.utc(2026, 9, 15, 5).add(Duration(seconds: seconds));

/// 0초에 판정이 오고 20초에 확정된 분류기.
ActivityClassifier _createConfirmedClassifier(String type) {
  final classifier = ActivityClassifier();
  classifier.observe(type, 'HIGH', _makeTime(0));
  classifier.settle(_makeTime(20));
  return classifier;
}

void main() {
  _registerConfirmationTests();
  _registerStillDecayTests();
  _registerRidingActivityTests();
  _registerVehicleMotionTests();
}

void _registerVehicleMotionTests() {
  // 열차 안에서도 폰은 승강장까지 걸어온 '걷기' 를 그대로 두는 일이 잦다.
  test('ActivityClassifier observeVehicleMotion over a confirmed walk '
      'is vehicle for 2 minutes', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observeVehicleMotion(_makeTime(30));
    classifier.settle(_makeTime(149));
    expect(classifier.current, 'vehicle');
    classifier.settle(_makeTime(150));
    expect(classifier.current, 'walk');
  });

  test('ActivityClassifier settle with walking started after the vehicle '
      'motion returns to walk', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observeVehicleMotion(_makeTime(30));
    classifier.observe('WALKING', 'HIGH', _makeTime(40));
    classifier.settle(_makeTime(59));
    expect(classifier.current, 'vehicle');
    classifier.settle(_makeTime(60));
    expect(classifier.current, 'walk');
  });
}

void _registerConfirmationTests() {
  test(
    'ActivityClassifier settle with candidate held 20 seconds confirms it',
    () {
      final classifier = ActivityClassifier();
      classifier.observe('WALKING', 'HIGH', _makeTime(0));
      expect(classifier.settle(_makeTime(19)), isFalse);
      expect(classifier.current, 'unknown');
      expect(classifier.settle(_makeTime(20)), isTrue);
      expect(classifier.current, 'walk');
    },
  );

  test('ActivityClassifier observe with the confirmed activity again '
      'drops the pending candidate', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', _makeTime(30));
    classifier.observe('WALKING', 'MEDIUM', _makeTime(40));
    expect(classifier.settle(_makeTime(60)), isFalse);
    expect(classifier.current, 'walk');
  });

  test('ActivityClassifier observe with STILL, LOW or UNKNOWN '
      'keeps the candidate and its start time', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', _makeTime(30));
    classifier.observe('STILL', 'HIGH', _makeTime(40));
    classifier.observe('ON_BICYCLE', 'LOW', _makeTime(45));
    classifier.observe('UNKNOWN', 'HIGH', _makeTime(45));
    classifier.observe('IN_VEHICLE', 'HIGH', _makeTime(45));
    expect(classifier.settle(_makeTime(49)), isFalse);
    expect(classifier.settle(_makeTime(50)), isTrue);
    expect(classifier.current, 'vehicle');
  });
}

void _registerStillDecayTests() {
  // 열차가 매끄럽게 달리면 폰은 대부분 STILL 을 준다. 그동안 승강장까지 걸어온 '걷기' 가 남아 있으면 안 된다.
  test('ActivityClassifier settle with STILL lasting 2 minutes '
      'resets current to unknown', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observe('STILL', 'HIGH', _makeTime(30));
    expect(classifier.settle(_makeTime(149)), isFalse);
    expect(classifier.current, 'walk');
    expect(classifier.settle(_makeTime(150)), isTrue);
    expect(classifier.current, 'unknown');
  });

  // 열차에서 실제로 오는 순서: 걷기 확정 → IN_VEHICLE 이 잠깐 → 다시 정지가 계속.
  test('ActivityClassifier settle confirming a candidate during STILL '
      'keeps the still clock running', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observe('IN_VEHICLE', 'HIGH', _makeTime(30));
    classifier.observe('STILL', 'HIGH', _makeTime(40));
    expect(classifier.settle(_makeTime(50)), isTrue);
    expect(classifier.current, 'vehicle');
    expect(classifier.settle(_makeTime(159)), isFalse);
    expect(classifier.settle(_makeTime(160)), isTrue);
    expect(classifier.current, 'unknown');
  });

  test('ActivityClassifier observe with movement during STILL '
      'restarts the still clock', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observe('STILL', 'HIGH', _makeTime(30));
    classifier.observe('WALKING', 'HIGH', _makeTime(140));
    classifier.observe('STILL', 'HIGH', _makeTime(150));
    expect(classifier.settle(_makeTime(269)), isFalse);
    expect(classifier.current, 'walk');
  });
}

void _registerRidingActivityTests() {
  test('ActivityClassifier resolveRidingActivity after vehicle decayed to '
      'unknown stays vehicle for 2 minutes', () {
    final classifier = _createConfirmedClassifier('IN_VEHICLE');
    classifier.observe('STILL', 'HIGH', _makeTime(30));
    classifier.settle(_makeTime(150));
    expect(classifier.current, 'unknown');
    expect(classifier.resolveRidingActivity(_makeTime(269)), 'vehicle');
    expect(classifier.resolveRidingActivity(_makeTime(270)), 'unknown');
  });

  test('ActivityClassifier resolveRidingActivity with walk confirmed after '
      'the decay returns walk', () {
    final classifier = _createConfirmedClassifier('IN_VEHICLE');
    classifier.observe('STILL', 'HIGH', _makeTime(30));
    classifier.settle(_makeTime(150));
    classifier.observe('WALKING', 'HIGH', _makeTime(155));
    classifier.settle(_makeTime(175));
    expect(classifier.current, 'walk');
    expect(classifier.resolveRidingActivity(_makeTime(175)), 'walk');
  });

  test('ActivityClassifier resolveRidingActivity after walk decayed to unknown '
      'returns unknown', () {
    final classifier = _createConfirmedClassifier('WALKING');
    classifier.observe('STILL', 'HIGH', _makeTime(30));
    classifier.settle(_makeTime(150));
    expect(classifier.current, 'unknown');
    expect(classifier.resolveRidingActivity(_makeTime(150)), 'unknown');
  });
}
