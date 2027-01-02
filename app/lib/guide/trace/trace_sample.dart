/// 안내 중 위치 샘플 한 건. 백엔드 POST /trips/{id}/traces 의 samples[] 원소와 1:1.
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
    this.pressureHpa,
  });

  /// toJson 을 되돌린다(폰에 남겨 둔 못 보낸 표본을 읽을 때).
  factory TraceSample.fromJson(Map<String, dynamic> json) => TraceSample(
    timestamp: DateTime.parse(json['timestamp'] as String),
    latitude: (json['latitude'] as num).toDouble(),
    longitude: (json['longitude'] as num).toDouble(),
    accuracyMeters: (json['accuracy_meters'] as num).toDouble(),
    mode: json['mode'] as String,
    activity: json['activity'] as String?,
    activityRaw: json['activity_raw'] as String?,
    activityConfidence: json['activity_confidence'] as String?,
    pressureHpa: (json['pressure_hpa'] as num?)?.toDouble(),
  );

  final DateTime timestamp;
  final double latitude;
  final double longitude;
  final double accuracyMeters;
  final String mode; // walk / bicycle / transit — 샘플 시점의 안내 구간 수단
  final String?
  activity; // 폰 활동 인식 판정(ActivityClassifier.current). 활동 인식을 못 켰으면 null
  final String? activityRaw; // 활동 인식이 준 원시 type(WALKING·IN_VEHICLE 등). 진단용
  final String? activityConfidence; // 그 신뢰도 등급(HIGH·MEDIUM·LOW)
  final double? pressureHpa; // 기압 센서 값. 센서가 없는 폰이면 null

  Map<String, dynamic> toJson() => {
    'timestamp': timestamp.toUtc().toIso8601String(),
    'latitude': latitude,
    'longitude': longitude,
    'accuracy_meters': accuracyMeters,
    'mode': mode,
    if (activity != null) 'activity': activity,
    if (activityRaw != null) 'activity_raw': activityRaw,
    if (activityConfidence != null) 'activity_confidence': activityConfidence,
    // 센서 값은 1020.8699951171875 처럼 길어, 그대로 보내면 밀린 1000개 묶음이 서버의 본문 한도(256KiB)를 넘을 수 있다.
    if (pressureHpa case final hpa?) 'pressure_hpa': (hpa * 100).round() / 100,
  };
}
