/// 거리 표기. 1km 미만은 m, 이상은 소수 한 자리 km("850m", "1.2km").
String formatDistance(num meters) => meters.round() < 1000
    ? '${meters.round()}m'
    : '${(meters / 1000).toStringAsFixed(1)}km';
