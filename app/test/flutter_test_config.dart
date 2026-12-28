import 'dart:async';

import 'package:sensors_plus/sensors_plus.dart';

/// 값이 오지 않는 센서. 테스트에는 센서 플러그인이 없어 안내를 시작하면 예외가 난다.
class _SilentSensors extends SensorsPlatform {
  @override
  Stream<BarometerEvent> barometerEventStream({
    Duration samplingPeriod = SensorInterval.normalInterval,
  }) => const Stream.empty();
}

/// flutter test 가 모든 테스트 파일을 이 함수로 감싸 돌린다.
Future<void> testExecutable(FutureOr<void> Function() testMain) async {
  SensorsPlatform.instance = _SilentSensors();
  await testMain();
}
