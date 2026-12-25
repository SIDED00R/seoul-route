import 'package:flutter/foundation.dart';
import 'package:latlong2/latlong.dart';

import '../route/itinerary.dart';
import '../route/leg_detail.dart';
import '../route/station_name.dart';
import 'geo.dart' as geo;
import 'leg_tracker.dart';
import 'transit_deviation.dart';

/// 내릴 역을 지나친 열차가 다음에 설 역. leg 는 타고 가던 구간이고, following 은 next 뒤에 설 역들(아는 데까지)이다.
class MissedStop {
  const MissedStop({
    required this.leg,
    required this.next,
    required this.following,
  });

  final Leg leg;
  final TransitStop next;
  final List<TransitStop> following;

  /// 역에 서 있거나 막 떠나는 표본까지 그 역에 있는 것으로 보는 거리. 10칸 열차 길이의 절반에 위치 오차를 더한 값이다.
  static const _atStationMeters = 150.0;

  /// 환승역에 선 동안 표본이 흔들리면 환승 통로를 지나 다음 열차 구간까지 넘어가므로 두 구간 앞까지 본다.
  static const _maxLegsBack = 2;

  /// 지금 구간이나 바로 앞 구간들의 지하철·철도 하차역 뒤 선로 위에 here 가 있으면 다음에 설 역을 찾는다. 다른 노선이나 반대
  /// 방향으로 갔으면 null.
  static MissedStop? find(LegTracker tracker, LatLng here) {
    final last = tracker.index;
    for (var i = last; i >= 0 && i >= last - _maxLegsBack; i--) {
      final missed = _findAfter(tracker.legs[i], here);
      if (missed != null) return missed;
    }
    return null;
  }

  static MissedStop? _findAfter(Leg leg, LatLng here) {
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
          following: leg.laterStops.sublist(k),
        );
      }
    }
    return null;
  }

  /// next 에서 다시 찾은 여정의 첫 구간 first 가 지금 탄 열차로 계속 가는 것인지. 같은 노선이라도 갈라지거나 지나치거나 먼저
  /// 끝나는 열차가 있어, 하차역까지 서는 역이 모두 같아야 그렇게 본다.
  bool staysOnTrain(Leg first) {
    final stations = [
      for (final stop in first.stops) formatStation(stop.name),
      formatStation(first.toName),
    ];
    return first.ridesRail &&
        first.route == leg.route &&
        listEquals(stations, [
          for (final stop in following.take(stations.length))
            formatStation(stop.name),
        ]);
  }

  /// 계속 타고 갈 구간 first 의 정차 맨 앞에 next 를 넣는다. 아직 next 에 닿지 않아, 빼면 남은 정거장을 하나 적게 센다.
  Leg prependNextStop(Leg first) => Leg.fromJson({
    ...first.raw,
    'stops': [
      {
        'name': next.name,
        'latitude': next.latitude,
        'longitude': next.longitude,
        'offset_seconds': 1, // 이 구간의 출발역이라 0초지만, 0 은 시각을 모르는 정차로 읽힌다
      },
      ...?first.raw['stops'] as List<dynamic>?,
    ],
  });

  /// "영등포역을 지나쳤습니다. 신길역에서 내려 갈아타세요". first 는 next 에서 다시 찾은 여정의 첫 구간이다.
  String describe(Leg first) {
    final missed = '${formatStation(leg.toName)}을 지나쳤습니다';
    if (staysOnTrain(first)) {
      return '$missed. 계속 타고 ${formatStation(first.toName)}에서 내리세요';
    }
    return '$missed. ${formatStation(next.name)}에서 ${first.ridesRail ? '내려 갈아타세요' : '내리세요'}';
  }
}
