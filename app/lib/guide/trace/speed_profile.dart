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

  /// "1.35 m/s (4.9 km/h, trip 3회)" / 표본이 없으면 "기본값 1.20 m/s".
  String get label => tripCount == 0
      ? '기본값 ${priorMetersPerSecond.toStringAsFixed(2)} m/s'
      : '${speedMetersPerSecond.toStringAsFixed(2)} m/s '
            '(${(speedMetersPerSecond * 3.6).toStringAsFixed(1)} km/h, trip $tripCount회)';
}
