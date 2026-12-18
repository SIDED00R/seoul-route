import 'dart:math';

import 'package:latlong2/latlong.dart';

/// 두 좌표 사이 거리(m, 하버사인).
double measureDistanceMeters(
  double latitude1,
  double longitude1,
  double latitude2,
  double longitude2,
) {
  const earthRadiusMeters = 6371000.0;
  final latitude1Radians = latitude1 * pi / 180,
      latitude2Radians = latitude2 * pi / 180;
  final deltaLatitudeRadians = (latitude2 - latitude1) * pi / 180,
      deltaLongitudeRadians = (longitude2 - longitude1) * pi / 180;
  final haversine =
      sin(deltaLatitudeRadians / 2) * sin(deltaLatitudeRadians / 2) +
      cos(latitude1Radians) *
          cos(latitude2Radians) *
          sin(deltaLongitudeRadians / 2) *
          sin(deltaLongitudeRadians / 2);
  return 2 * earthRadiusMeters * asin(sqrt(haversine));
}

/// 점을 경로선(폴리라인)에 내린 결과. distanceMeters 는 경로선까지 거리, alongMeters 는 경로선 시작부터 그 지점까지의
/// 길이.
class Projection {
  const Projection({required this.distanceMeters, required this.alongMeters});

  final double distanceMeters;
  final double alongMeters;
}

/// 점을 경로선의 각 선분에 투영해 가장 가까운 지점을 찾는다. 서울 범위(위도 37도대)에서만 쓰므로 위경도를
/// 미터 평면으로 근사한다(위도 1도 = 111,195m, 경도는 cos(위도) 배).
Projection projectOnPolyline(
  double latitude,
  double longitude,
  List<LatLng> points,
) {
  if (points.isEmpty) {
    return const Projection(distanceMeters: double.infinity, alongMeters: 0);
  }
  const metersPerDegree = 111195.0;
  final metersPerLongitudeDegree = metersPerDegree * cos(latitude * pi / 180),
      metersPerLatitudeDegree = metersPerDegree;
  double projectX(LatLng point) => point.longitude * metersPerLongitudeDegree;
  double projectY(LatLng point) => point.latitude * metersPerLatitudeDegree;
  final pointX = longitude * metersPerLongitudeDegree,
      pointY = latitude * metersPerLatitudeDegree;
  if (points.length == 1) {
    final deltaX = pointX - projectX(points[0]),
        deltaY = pointY - projectY(points[0]);
    return Projection(
      distanceMeters: sqrt(deltaX * deltaX + deltaY * deltaY),
      alongMeters: 0,
    );
  }
  var bestMeters = double.infinity, bestAlongMeters = 0.0, alongMeters = 0.0;
  for (var i = 0; i + 1 < points.length; i++) {
    final firstX = projectX(points[i]), firstY = projectY(points[i]);
    final secondX = projectX(points[i + 1]), secondY = projectY(points[i + 1]);
    final vectorX = secondX - firstX, vectorY = secondY - firstY;
    final segmentLengthMeters = sqrt(vectorX * vectorX + vectorY * vectorY);
    var fraction = 0.0;
    if (segmentLengthMeters > 0) {
      fraction =
          ((pointX - firstX) * vectorX + (pointY - firstY) * vectorY) /
          (segmentLengthMeters * segmentLengthMeters);
      fraction = fraction.clamp(0.0, 1.0);
    }
    final deltaX = pointX - (firstX + vectorX * fraction),
        deltaY = pointY - (firstY + vectorY * fraction);
    final meters = sqrt(deltaX * deltaX + deltaY * deltaY);
    if (meters < bestMeters) {
      bestMeters = meters;
      bestAlongMeters = alongMeters + segmentLengthMeters * fraction;
    }
    alongMeters += segmentLengthMeters;
  }
  return Projection(distanceMeters: bestMeters, alongMeters: bestAlongMeters);
}
