// 안내 중 위치 샘플 한 건. 백엔드 POST /trips/{id}/traces 의 samples[] 원소와 1:1.
class TraceSample {
  const TraceSample({
    required this.timestamp,
    required this.latitude,
    required this.longitude,
    required this.accuracyMeters,
    required this.mode,
    this.activity,
    this.activityRaw,
    this.activityConfidence,
  });

  final DateTime timestamp;
  final double latitude;
  final double longitude;
  final double accuracyMeters;
  final String mode; // walk / bicycle / transit — 샘플 시점의 안내 구간 수단
  final String?
  activity; // 폰 활동 인식 판정 walk / bicycle / vehicle / still / unknown, 못 받으면 null
  final String? activityRaw; // 활동 인식이 준 원시 type(WALKING·IN_VEHICLE 등). 진단용
  final String? activityConfidence; // 그 신뢰도 등급(HIGH·MEDIUM·LOW)

  Map<String, dynamic> toJson() => {
    'timestamp': timestamp.toUtc().toIso8601String(),
    'latitude': latitude,
    'longitude': longitude,
    'accuracy_meters': accuracyMeters,
    'mode': mode,
    if (activity != null) 'activity': activity,
    if (activityRaw != null) 'activity_raw': activityRaw,
    if (activityConfidence != null) 'activity_confidence': activityConfidence,
  };
}

/// 사용자 속도 프로파일 한 수단(GET /users/me/speed 의 walk / bicycle).
class SpeedProfile {
  const SpeedProfile({
    required this.speedMetersPerSecond,
    required this.tripCount,
    required this.priorMetersPerSecond,
  });

  final double speedMetersPerSecond;
  final int tripCount;
  final double priorMetersPerSecond;

  factory SpeedProfile.fromJson(Map<String, dynamic> json) => SpeedProfile(
    speedMetersPerSecond: (json['speed_mps'] as num).toDouble(),
    tripCount: (json['trip_count'] as num).toInt(),
    priorMetersPerSecond: (json['prior_mps'] as num).toDouble(),
  );

  /// "1.35 m/s (4.9 km/h, trip 3회)" / 표본이 없으면 "기본값 1.2 m/s".
  String get label => tripCount == 0
      ? '기본값 ${priorMetersPerSecond.toStringAsFixed(2)} m/s'
      : '${speedMetersPerSecond.toStringAsFixed(2)} m/s '
            '(${(speedMetersPerSecond * 3.6).toStringAsFixed(1)} km/h, trip $tripCount회)';
}
