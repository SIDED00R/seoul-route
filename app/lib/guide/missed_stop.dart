import 'package:latlong2/latlong.dart';

import '../route/itinerary.dart';
import '../route/leg_detail.dart';
import '../route/station_name.dart';
import 'geo.dart' as geo;
import 'leg_tracker.dart';
import 'transit_deviation.dart';

/// 내릴 역을 지나친 열차가 다음에 설 역. leg 는 타고 가던 구간이고, following 은 next 뒤에 설 역 이름(모르면 빈 문자열)이다.
class MissedStop {
  const MissedStop({
    required this.leg,
    required this.next,
    required this.following,
  });

  final Leg leg;
  final TransitStop next;
  final String following;

  /// 역에 서 있거나 막 떠나는 표본까지 그 역에 있는 것으로 보는 거리. 10칸 열차 길이의 절반에 위치 오차를 더한 값이다.
  static const _atStationMeters = 150.0;

  /// 지금 타고 있거나 방금 내린 지하철·철도 구간의 하차역 뒤 선로 위에 here 가 있으면 다음에 설 역을 찾는다. 다른 노선이나
  /// 반대 방향으로 갔으면 null.
  static MissedStop? find(LegTracker tracker, LatLng here) {
    final i = tracker.index;
    final leg = tracker.current.ridesRail || i == 0
        ? tracker.current
        : tracker.legs[i - 1];
    if (!leg.ridesRail || leg.laterStops.isEmpty) return null;
    final stations = [
      LatLng(leg.toLatitude, leg.toLongitude),
      for (final stop in leg.laterStops) LatLng(stop.latitude, stop.longitude),
    ];
    final projection = geo.projectOnPolyline(
      here.latitude,
      here.longitude,
      stations,
    );
    if (projection.distanceMeters > TransitDeviationDetector.offLineMeters) {
      return null;
    }
    var alongMeters = 0.0;
    for (var k = 1; k < stations.length; k++) {
      alongMeters += geo.measureDistanceMeters(
        stations[k - 1].latitude,
        stations[k - 1].longitude,
        stations[k].latitude,
        stations[k].longitude,
      );
      if (projection.alongMeters <= alongMeters + _atStationMeters) {
        return MissedStop(
          leg: leg,
          next: leg.laterStops[k - 1],
          following: k < leg.laterStops.length ? leg.laterStops[k].name : '',
        );
      }
    }
    return null;
  }

  /// next 에서 다시 찾은 여정의 첫 구간 first 가 지금 탄 열차로 계속 가는 것인지. 노선과 가는 방향이 같으면 그렇게 본다.
  bool staysOnTrain(Leg first) =>
      first.ridesRail &&
      first.route == leg.route &&
      following.isNotEmpty &&
      formatStation(first.nextStop) == formatStation(following);

  /// "영등포역을 지나쳤습니다. 신길역에서 내려 갈아타세요". first 는 next 에서 다시 찾은 여정의 첫 구간이다.
  String describe(Leg first) {
    final missed = '${formatStation(leg.toName)}을 지나쳤습니다';
    if (staysOnTrain(first)) {
      return '$missed. 계속 타고 ${formatStation(first.toName)}에서 내리세요';
    }
    return '$missed. ${formatStation(next.name)}에서 ${first.ridesRail ? '내려 갈아타세요' : '내리세요'}';
  }
}
