import 'package:latlong2/latlong.dart';

import '../place/place.dart';
import '../route/itinerary.dart';
import '../route/leg_endpoint_name.dart';
import '../route/plan_request.dart';
import 'leg_tracker.dart';
import 'voice_guide.dart';

/// 다시 찾기 한 번에 필요한 것. searching·found 는 상태줄 문구, utterance 는 다시 찾은 뒤 읽는 문장이다.
class Replan {
  const Replan({
    required this.plan,
    required this.searching,
    required this.found,
    required this.utterance,
    required this.apply,
  });

  final PlanRequest plan;
  final String searching;
  final String found;
  final String utterance;

  /// plan 의 결과를 안내 구간에 갈아 끼운다. 쓸 결과가 없으면 아무것도 바꾸지 않고 false 를 돌려준다.
  final bool Function(PlanResult result) apply;
}

/// 계획과 다르게 움직였을 때 무엇을 다시 찾고 결과를 어느 구간에 갈아 끼울지 담은 Replan 을 만든다. 서버에 묻고, 문구를
/// 보여 주고 읽고, Replan.apply 를 부르는 일은 GuideSession 이 한다.
class LegReplanner {
  LegReplanner({
    required this._request,
    required this._tracker,
    required this._voice,
    required this._readClock,
  });

  final PlanRequest _request;
  final LegTracker _tracker;
  final VoiceGuide _voice;
  final DateTime Function() _readClock;

  /// 남은 여정을 통째로 다시 찾았으면 그 여정의 도착 시각(밀린 시간 더하기 전).
  DateTime? replannedEnd;

  /// 남은 여정을 지금 자리에서 목적지까지 다시 찾은 여정으로 갈아 끼우는 Replan 을 만든다. onBoard 면 서버가 가까운 역에서
  /// 열차를 타고 있는 것으로 찾고, 그 역에서 지하철·철도를 바로 타는 여정을 고른다(없으면 첫 여정). 서버 순서는 추천순이다.
  /// 내려서 걸으면(onBoard 아님) 지금 구간은 마친 것으로 남기고 그 뒤를, 열차로 가면 지금 구간부터 갈아 끼운다.
  Replan buildTripReplan(LatLng from, {required bool onBoard}) => Replan(
    plan: PlanRequest(
      origin: _buildHere(from),
      originOnBoard: onBoard,
      destination: _request.destination,
      segmentModes: _request.segmentModes,
      bikeLimitMinutes: _request.bikeLimitMinutes,
    ),
    searching: onBoard ? '열차 안에서 다시 찾는 중…' : '지하철에서 내린 것 같아 다시 찾는 중…',
    found: onBoard ? '타고 있는 열차 기준으로 다시 찾았습니다' : '내린 곳에서 다시 찾았습니다',
    utterance: onBoard
        ? '계획과 다른 열차로 가고 있는 것 같아 경로를 다시 찾았습니다'
        : '지하철에서 내린 것 같아 지금 위치에서 경로를 다시 찾았습니다',
    apply: (result) => _applyTrip(result, onBoard: onBoard),
  );

  bool _applyTrip(PlanResult result, {required bool onBoard}) {
    final itineraries = result.itineraries
        .where((itinerary) => itinerary.legs.isNotEmpty)
        .toList();
    if (itineraries.isEmpty) return false;
    final chosen = onBoard
        ? itineraries.firstWhere(
            (itinerary) => itinerary.legs.first.ridesRail,
            orElse: () => itineraries.first,
          )
        : itineraries.first;
    final before = _tracker.legs.length;
    _tracker.replaceRest(
      _renameOriginToHere(chosen.legs),
      _readClock(),
      keepCurrent: !onBoard,
    );
    replannedEnd = DateTime.tryParse(chosen.end);
    final after = _tracker.legs.length;
    for (var k = _tracker.index; k < (before > after ? before : after); k++) {
      _voice.forget('L$k:');
    }
    return true;
  }

  /// 현재 위치에서 이 구간의 도착지까지 도보로 다시 찾아 구간을 갈아 끼우는 Replan 을 만든다. 뒤 구간은 그대로 둔다 —
  /// 다시 찾은 결과로 뒤 탑승을 놓치는 경우는 보지 않는다.
  Replan buildLegReplan(LatLng from) => _buildWalkingReplan(
    from,
    count: 1,
    searching: '경로를 벗어나 다시 찾는 중…',
    found: '경로를 다시 찾았습니다',
    utterance: '경로를 벗어나 다시 찾았습니다',
  );

  /// 자전거 구간과 바로 뒤 도보 구간(있으면)을 현재 위치에서 그 도보 구간 끝(다음 탑승 정류장이나 목적지)까지 걷는 경로로
  /// 갈아 끼우는 Replan 을 만든다.
  Replan buildBikeReturnReplan(LatLng from) {
    final i = _tracker.index;
    final count =
        i + 1 < _tracker.legs.length && _tracker.legs[i + 1].mode == 'WALK'
        ? 2
        : 1;
    return _buildWalkingReplan(
      from,
      count: count,
      searching: '반납한 곳에서 걸어가는 경로를 찾는 중…',
      found: '반납한 곳에서 걸어가는 경로로 안내합니다',
      utterance: '따릉이를 반납한 곳에서 걸어가는 경로로 다시 안내합니다',
    );
  }

  /// 현재 구간부터 count 개를 현재 위치에서 그 마지막 구간의 도착지까지 걷는 경로로 갈아 끼우는 Replan 을 만든다.
  Replan _buildWalkingReplan(
    LatLng from, {
    required int count,
    required String searching,
    required String found,
    required String utterance,
  }) {
    final target = _tracker.legs[_tracker.index + count - 1];
    final targetName = resolveLegEndpointName(
      _request,
      target.toName,
      target.toLatitude,
      target.toLongitude,
    );
    return Replan(
      plan: PlanRequest(
        origin: _buildHere(from),
        destination: Place(
          name: targetName,
          address: '',
          latitude: target.toLatitude,
          longitude: target.toLongitude,
        ),
        segmentModes: const [SegmentMode.walk],
      ),
      searching: searching,
      found: found,
      utterance: utterance,
      apply: (result) => _applyWalking(result, target, targetName, count),
    );
  }

  bool _applyWalking(
    PlanResult result,
    Leg target,
    String targetName,
    int count,
  ) {
    var fresh = result.itineraries.isEmpty
        ? const <Leg>[]
        : _renameOriginToHere(result.itineraries.first.legs);
    // 도보 재탐색 응답에는 도착지 이름("Destination" 으로 온다)과 체류하는 경유지 표식이 없어 원래 구간 것을 새 마지막
    // 구간에 옮긴다. raw 를 고치는 이유는 _renameOriginToHere 와 같다.
    if (fresh.isNotEmpty && fresh.last.raw.isNotEmpty) {
      fresh = [
        ...fresh.take(fresh.length - 1),
        Leg.fromJson({
          ...fresh.last.raw,
          if (fresh.last.toName == 'Destination') 'to_name': targetName,
          if (target.stayVia > 0) 'stay_via': target.stayVia,
          if (target.stayVia > 0) 'stay_seconds': target.staySeconds,
        }),
      ];
    }
    if (fresh.isEmpty) return false;
    _tracker.replaceCurrent(fresh, _readClock(), count: count);
    _voice.forget('L${_tracker.index}:');
    return true;
  }

  static Place _buildHere(LatLng from) => Place(
    name: '현재 위치',
    address: '',
    latitude: from.latitude,
    longitude: from.longitude,
  );

  /// 다시 찾은 첫 구간의 출발 이름을 "현재 위치" 로 고친다. 서버는 "Origin" 으로 주고 resolveLegEndpointName 은 그것을 안내 요청
  /// 지점(출발·경유·도착) 중 가장 가까운 이름으로 바꾸는데, 다시 찾은 출발은 그 지점들이 아니다. raw 에도 넣어야 안내
  /// 저장본을 되살렸을 때 남는다. 코드로 만든 구간(raw 가 빈 테스트용)은 그대로 둔다.
  static List<Leg> _renameOriginToHere(List<Leg> fresh) {
    if (fresh.isEmpty ||
        fresh.first.fromName != 'Origin' ||
        fresh.first.raw.isEmpty) {
      return fresh;
    }
    return [
      Leg.fromJson({...fresh.first.raw, 'from_name': '현재 위치'}),
      ...fresh.skip(1),
    ];
  }
}
