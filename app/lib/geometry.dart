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

double measureBetweenMeters(LatLng from, LatLng to) => measureDistanceMeters(
  from.latitude,
  from.longitude,
  to.latitude,
  to.longitude,
);

/// 점을 경로선(폴리라인)에 내린 결과. distanceMeters 는 경로선까지 거리, alongMeters 는 경로선 시작부터 그 지점까지의
/// 길이.
class Projection {
  const Projection({required this.distanceMeters, required this.alongMeters});

  final double distanceMeters;
  final double alongMeters;
}

/// 점을 경로선의 각 선분에 투영해 가장 가까운 지점을 찾는다. 좁은 범위의 경로선에만 쓰므로 위경도를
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
    final segment = _projectOnSegment(
      pointX,
      pointY,
      projectX(points[i]),
      projectY(points[i]),
      projectX(points[i + 1]),
      projectY(points[i + 1]),
    );
    if (segment.distanceMeters < bestMeters) {
      bestMeters = segment.distanceMeters;
      bestAlongMeters =
          alongMeters + segment.segmentLengthMeters * segment.fraction;
    }
    alongMeters += segment.segmentLengthMeters;
  }
  return Projection(distanceMeters: bestMeters, alongMeters: bestAlongMeters);
}

/// 점(pointX, pointY)을 선분(first → second)에 내린다. fraction 은 선분 위 위치(0~1)다.
({double distanceMeters, double fraction, double segmentLengthMeters})
_projectOnSegment(
  double pointX,
  double pointY,
  double firstX,
  double firstY,
  double secondX,
  double secondY,
) {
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
  return (
    distanceMeters: sqrt(deltaX * deltaX + deltaY * deltaY),
    fraction: fraction,
    segmentLengthMeters: segmentLengthMeters,
  );
}
