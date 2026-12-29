import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_activity_recognition/flutter_activity_recognition.dart';
import 'package:geolocator/geolocator.dart';
import 'package:sensors_plus/sensors_plus.dart';

import 'background_location.dart';

/// 안내 중에 켜 두는 위치 스트림(포그라운드 서비스)과 폰 활동 인식과 기압 센서. 받은 값은 그대로 넘기고 판정은 하지 않는다.
class GuideSensors {
  /// 위치 요청 간격. 화면의 내 위치와 구간 넘김이 바로 따라오게 짧게 둔다. 서버로 올리는 표본은 TraceUploader 가
  /// 5초 간격으로 솎는다.
  static const _positionInterval = Duration(seconds: 2);

  /// 기압 센서를 읽는 간격. 계단으로 내려가는 것을 보는 데는 이만큼이면 되고, 더 짧으면 배터리만 쓴다.
  static const _pressureInterval = Duration(seconds: 1);

  StreamSubscription<Position>? _positions;
  StreamSubscription<Activity>? _activities;
  StreamSubscription<BarometerEvent>? _pressures;

  /// 위치 권한이 있고 기기 위치 서비스가 켜져 있는지 본다. 권한이 없으면 묻는다. 안내할 수 있으면 null, 아니면 사용자에게 보일
  /// 이유.
  static Future<String?> findLocationProblem() async {
    var permission = await Geolocator.checkPermission();
    if (permission == LocationPermission.denied) {
      permission = await Geolocator.requestPermission();
    }
    if (permission == LocationPermission.denied ||
        permission == LocationPermission.deniedForever) {
      return '위치 권한이 없어 안내를 시작할 수 없습니다. 설정에서 허용한 뒤 다시 시작하세요.';
    }
    if (!await Geolocator.isLocationServiceEnabled()) {
      return '기기 위치 서비스가 꺼져 있습니다.';
    }
    return null;
  }

  /// 위치 스트림을 연다. onLost 는 위치를 받지 못하게 됐을 때 부른다.
  void listenPosition(
    void Function(Position position) onPosition, {
    required VoidCallback onLost,
  }) {
    _positions =
        Geolocator.getPositionStream(
          locationSettings: buildGuideLocationSettings(_positionInterval),
        ).listen(
          onPosition,
          onError: (error) {
            if (kDebugMode) debugPrint('position stream failed: $error');
            onLost();
          },
        );
  }

  /// 활동 인식을 켠다. 권한이 없거나 플러그인·Play 서비스가 없거나, 권한을 묻는 동안 안내가 끝났으면(isAbandoned) 켜지 않고
  /// false.
  Future<bool> listenActivity(
    void Function(Activity activity) onActivity, {
    required bool Function() isAbandoned,
  }) async {
    final recognition = FlutterActivityRecognition.instance;
    try {
      var permission = await recognition.checkPermission();
      if (permission == ActivityPermission.DENIED) {
        permission = await recognition.requestPermission();
      }
      if (isAbandoned() || permission != ActivityPermission.GRANTED) {
        return false;
      }
      _activities = recognition.activityStream.listen(
        onActivity,
        onError: (error) {
          if (kDebugMode) debugPrint('activity stream failed: $error');
        },
      );
      return true;
    } catch (e) {
      if (kDebugMode) debugPrint('activity recognition failed: $e');
      return false;
    }
  }

  /// 기압 센서를 켠다. 센서가 없는 폰에서는 아무 값도 오지 않는다.
  void listenPressure(void Function(double pressureHpa) onPressure) {
    _pressures = barometerEventStream(samplingPeriod: _pressureInterval).listen(
      (event) => onPressure(event.pressure),
      onError: (error) {
        if (kDebugMode) debugPrint('pressure stream failed: $error');
      },
    );
  }

  /// 켠 것을 모두 끊는다. 위치 스트림을 끊으면 포그라운드 서비스도 내려간다.
  Future<void> cancel() async {
    final cancelling = [
      ?_positions?.cancel(),
      ?_activities?.cancel(),
      ?_pressures?.cancel(),
    ];
    // 기다리는 동안 켜진 활동 인식은 남겨 두어 다음 cancel 이 끊게 한다.
    _positions = null;
    _activities = null;
    _pressures = null;
    await Future.wait(cancelling);
  }
}
