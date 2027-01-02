import 'dart:math';

import 'package:latlong2/latlong.dart';

import '../../itinerary/itinerary.dart';
import '../../itinerary/leg_endpoint_name.dart';
import '../../itinerary/station_name.dart';
import '../../place/place.dart';
import '../../plan/plan_request.dart';
import '../progress/leg_tracker.dart';
import '../voice/cue_announcer.dart';
import 'missed_stop.dart';
import 'nearby_station.dart';

/// 다시 찾은 뒤 알릴 것. status 는 상태줄 문구, utterance 는 읽는 문장이다. staysOnTrain 은 새 첫 구간이 지금 탄 열차로
/// 계속 가는 것이라는 뜻이다.
class ReplanNotice {
  const ReplanNotice({
    required this.status,
    required this.utterance,
    this.staysOnTrain = false,
  });

  final String status;
  final String utterance;
  final bool staysOnTrain;
}

/// 다시 찾기 한 번에 필요한 것. searching 은 찾는 동안의, notFound 는 결과가 없을 때의 상태줄 문구다.
class Replan {
  const Replan({
    required this.plan,
    required this.searching,
    this.notFound = '다시 찾은 경로가 없습니다 — 원래 경로로 안내합니다',
    this.approach = const [],
    required this.apply,
  });

  final PlanRequest plan;
  final String searching;
  final String notFound;

  /// 다시 찾은 여정이 시작하는 역까지 타고 가는 선로(내릴 역을 지나쳤을 때). 여정에는 없지만 계획된 움직임이다.
  final List<LatLng> approach;

  /// plan 의 결과를 안내 구간에 갈아 끼운다. 쓸 결과가 없으면 아무것도 바꾸지 않고 null 을 돌려준다.
  final ReplanNotice? Function(PlanResult result) apply;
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
  final CueAnnouncer _voice;
  final DateTime Function() _readClock;

  /// 남은 여정을 통째로 다시 찾았으면 그 여정의 도착 시각(밀린 시간 더하기 전).
  DateTime? replannedEnd;

  /// 계획에 없는 역에 들어가 갈아 끼운 탑승 구간. 그런 적이 없으면 null.
  Leg? enteredBoarding;

  /// 지하철에서 내려 걷고 있을 때, 남은 여정을 지금 자리에서 목적지까지 다시 찾은 여정으로 갈아 끼우는 Replan 을 만든다.
  /// 지금 구간은 마친 것으로 남기고 그 뒤를 갈아 끼운다.
  Replan buildAlightedReplan(LatLng from) => Replan(
    plan: _buildTripRequest(from, onBoard: false),
    searching: '지하철에서 내린 것 같아 다시 찾는 중…',
    apply: (result) => _applyTrip(_findFirst(result), keepCurrent: true) == null
        ? null
        : const ReplanNotice(
            status: '내린 곳에서 다시 찾았습니다',
            utterance: '지하철에서 내린 것 같아 지금 위치에서 경로를 다시 찾았습니다',
          ),
  );

  /// 계획과 다른 열차나 계획에 없는 열차로 가고 있을 때, 지금 구간부터 다시 찾은 여정으로 갈아 끼우는 Replan 을 만든다. 내릴 역을
  /// 지나쳤으면 그 열차가 다음에 설 역에서, 아니면 서버가 from 에서 가까운 역에서 열차를 타고 있는 것으로 찾는다. 그 역에서
  /// 지하철·철도를 바로 타는 여정을 고르고, 없으면 첫 여정이다(서버 순서는 추천순이다).
  Replan buildOnBoardReplan(LatLng from) {
    final missed = MissedStop.find(_tracker, from);
    final station = missed == null
        ? from
        : LatLng(missed.next.latitude, missed.next.longitude);
    final approach = missed == null
        ? const <LatLng>[]
        : [LatLng(missed.leg.toLatitude, missed.leg.toLongitude), station];
    return Replan(
      plan: _buildTripRequest(station, onBoard: true),
      searching: missed == null ? '열차 안에서 다시 찾는 중…' : '내릴 역을 지나쳐 다시 찾는 중…',
      notFound: '아직 다시 찾지 못했습니다 — 다음 역에 가까워지면 다시 찾습니다',
      approach: approach,
      apply: (result) {
        final first = _applyTrip(
          _findStartingOnRail(result) ?? _findFirst(result),
          keepCurrent: false,
          missed: missed,
          approach: approach,
        );
        if (first == null) return null;
        if (missed == null) {
          return const ReplanNotice(
            status: '타고 있는 열차 기준으로 다시 찾았습니다',
            utterance: '계획에 없는 열차를 타고 있는 것 같아 경로를 다시 찾았습니다',
          );
        }
        final text = missed.describe(first);
        return ReplanNotice(
          status: text,
          utterance: text,
          staysOnTrain: missed.staysOnTrain(first),
        );
      },
    );
  }

  /// 계획에 없는 역 station 에 열차를 타러 들어갔을 때, 지금 구간부터 그 역에서 지하철·철도를 바로 타는 여정으로 갈아 끼우는
  /// Replan 을 만든다. 그런 여정이 없으면 원래 경로를 둔다.
  Replan buildEnteredStationReplan(NearbyStation station) {
    final name = formatStation(station.name);
    final text = '$name에서 지하철을 타는 경로로 바꿨습니다';
    return Replan(
      plan: _buildTripRequest(station.position, onBoard: true),
      searching: '$name에서 지하철을 타는 경로를 찾는 중…',
      apply: (result) {
        if (_applyTrip(_findStartingOnRail(result), keepCurrent: false) ==
            null) {
          return null;
        }
        enteredBoarding = _tracker.current;
        return ReplanNotice(status: text, utterance: text);
      },
    );
  }

  /// 계획에 없는 역에 들어갔다가 타지 않고 나왔을 때, 지금 구간부터 지금 자리에서 다시 찾은 여정으로 갈아 끼우는 Replan 을 만든다.
  Replan buildLeftStationReplan(LatLng from) => Replan(
    plan: _buildTripRequest(from, onBoard: false),
    searching: '역에서 나와 다시 찾는 중…',
    apply: (result) =>
        _applyTrip(_findFirst(result), keepCurrent: false) == null
        ? null
        : const ReplanNotice(
            status: '역에서 나온 곳에서 다시 찾았습니다',
            utterance: '역에서 나온 것 같아 지금 위치에서 경로를 다시 찾았습니다',
          ),
  );

  /// 사용자가 다시 찾기를 눌렀을 때, 지금 구간부터 지금 자리에서 다시 찾은 여정으로 갈아 끼우는 Replan 을 만든다. 지하철·철도
  /// 구간과 역 안 환승 통로에서는 가까운 역 안에서 출발하는 것으로 찾고, 거기서 열차를 바로 타는 여정을 먼저 고른다.
  Replan buildRequestedReplan(LatLng from) {
    final current = _tracker.current;
    final insideStation = current.ridesRail || current.inStation;
    return Replan(
      plan: _buildTripRequest(from, onBoard: insideStation),
      searching: '지금 위치에서 다시 찾는 중…',
      notFound: insideStation
          ? '다시 찾은 경로가 없습니다 — 열차가 역에 섰을 때 다시 눌러 주세요'
          : '다시 찾은 경로가 없습니다 — 원래 경로로 안내합니다',
      apply: (result) {
        final onRail = insideStation ? _findStartingOnRail(result) : null;
        final chosen = onRail ?? _findFirst(result);
        if (_applyTrip(chosen, keepCurrent: false) == null) return null;
        return const ReplanNotice(
          status: '지금 위치에서 다시 찾았습니다',
          utterance: '지금 위치에서 경로를 다시 찾았습니다',
        );
      },
    );
  }

  /// from 에서 목적지까지 처음 요청의 수단으로 찾는 요청. 버스나 도보, 따릉이만으로 찾은 안내에서 열차를 타면(onBoard) 그
  /// 수단으로는 열차가 나오지 않아 대중교통으로 찾는다.
  PlanRequest _buildTripRequest(LatLng from, {required bool onBoard}) {
    final modes = _request.segmentModes;
    final excludesRail = switch (modes.firstOrNull) {
      SegmentMode.bus || SegmentMode.walk || SegmentMode.bike => true,
      _ => false,
    };
    return PlanRequest(
      origin: _buildHere(from),
      originOnBoard: onBoard,
      destination: _request.destination,
      segmentModes: onBoard && excludesRail
          ? const [SegmentMode.transit]
          : modes,
      bikeLimitMinutes: _request.bikeLimitMinutes,
      destinationBuildingSeconds: _request.destinationBuildingSeconds,
    );
  }

  static Itinerary? _findFirst(PlanResult result) => result.itineraries
      .where((itinerary) => itinerary.legs.isNotEmpty)
      .firstOrNull;

  static Itinerary? _findStartingOnRail(PlanResult result) => result.itineraries
      .where((itinerary) => itinerary.legs.firstOrNull?.ridesRail ?? false)
      .firstOrNull;

  /// 고른 여정을 갈아 끼우고 그 첫 구간(받은 그대로)을 돌려준다. chosen 이 null 이면 null. keepCurrent 는 LegTracker.replaceRest
  /// 와 같다. missed 와 approach 는 내릴 역을 지나쳤을 때 다음에 설 역과 거기까지의 선로다.
  Leg? _applyTrip(
    Itinerary? chosen, {
    required bool keepCurrent,
    MissedStop? missed,
    List<LatLng> approach = const [],
  }) {
    if (chosen == null) return null;
    final first = chosen.legs.first;
    final staysOnTrain = missed != null && missed.staysOnTrain(first);
    final beforeCount = _tracker.legs.length;
    _tracker.replaceRest(
      staysOnTrain
          ? [missed.prependNextStop(first), ...chosen.legs.skip(1)]
          : _renameOriginToHere(chosen.legs),
      _readClock(),
      keepCurrent: keepCurrent,
      approach: staysOnTrain ? approach : const [],
    );
    replannedEnd = DateTime.tryParse(chosen.end);
    final legCount = max(beforeCount, _tracker.legs.length);
    for (var k = _tracker.index; k < legCount; k++) {
      _voice.forget('L$k:');
    }
    return first;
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
      apply: (result) => _applyWalking(result, target, targetName, count)
          ? ReplanNotice(status: found, utterance: utterance)
          : null,
    );
  }

  bool _applyWalking(
    PlanResult result,
    Leg target,
    String targetName,
    int count,
  ) {
    final fresh = result.itineraries.isEmpty
        ? const <Leg>[]
        : _renameOriginToHere(result.itineraries.first.legs);
    if (fresh.isEmpty) return false;
    // 도보 재탐색 응답에는 도착지 이름("Destination" 으로 온다)과 체류하는 경유지 표식이 없어 원래 구간 것을 새 마지막
    // 구간에 옮긴다. raw 를 고치는 이유는 _renameOriginToHere 와 같다.
    final last = Leg.fromJson({
      ...fresh.last.raw,
      if (fresh.last.toName == 'Destination') 'to_name': targetName,
      if (target.stayVia > 0) 'stay_via': target.stayVia,
      if (target.stayVia > 0) 'stay_seconds': target.staySeconds,
    });
    _tracker.replaceCurrent(
      [...fresh.take(fresh.length - 1), last],
      _readClock(),
      count: count,
    );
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
  /// 저장본을 되살렸을 때 남는다.
  static List<Leg> _renameOriginToHere(List<Leg> fresh) {
    if (fresh.isEmpty || fresh.first.fromName != 'Origin') return fresh;
    return [
      Leg.fromJson({...fresh.first.raw, 'from_name': '현재 위치'}),
      ...fresh.skip(1),
    ];
  }
}
