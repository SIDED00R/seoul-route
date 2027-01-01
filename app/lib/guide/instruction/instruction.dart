import '../../itinerary/itinerary.dart';
import '../../itinerary/leg_detail.dart';
import '../../itinerary/leg_endpoint_name.dart';
import '../../itinerary/station_name.dart';
import '../../plan/plan_request.dart';

/// 안내 화면에 넣을 문구. headline 은 지금 할 일 한 문장, details 는 그 아래 덧붙는 사실(다음 정차역, 탈 문)이다.
/// headline 은 실시간 남은 거리·정거장 수가 들어가 매 위치마다 바뀐다. utterance 는 읽어 줄 문장이고 cueKey 는 그 안내
/// 시점의 이름(탑승·하차·몇 번째 회전)이다 — CueAnnouncer 는 같은 cueKey 를 한 번만 읽는다.
class Instruction {
  const Instruction({
    required this.headline,
    this.nextArrivals = '',
    this.details = const [],
    required this.next,
    this.utterance,
    this.cueKey = '',
  });

  final String headline;

  /// 기다리는 차가 오는 시간("다음 열차 3분 뒤 …"). 기다리는 중이 아니거나 모르면 빈 문자열.
  final String nextArrivals;
  final List<String> details;

  /// 자리가 한 덩어리뿐인 곳(알림창, 미니 지도)에 쓰는 지금 할 일. 뒤가 잘리므로 차가 오는 시간을 앞에 둔다.
  String get now => [
    if (nextArrivals.isNotEmpty) nextArrivals,
    headline,
    ...details,
  ].join(' · ');

  final String next;
  final String? utterance;
  final String cueKey;
}

/// 다 건넌 것으로 보는 거리(넓은 도로의 폭). 횡단보도 단계는 건넌 뒤에도 다음 행동까지 이어지므로, 시작점에서 이보다
/// 멀어지면 화면 문구에서 "횡단보도를 건너"를 뺀다.
const _crosswalkMeters = 40.0;

/// 회전 방향 문구(OTP relativeDirection). entrance 는 역 출입구 이름, exit 은 회전교차로 출구 번호.
String _formatTurnPhrase(
  String direction, {
  String entrance = '',
  String exit = '',
}) {
  switch (direction) {
    case 'DEPART':
      return '출발';
    case 'CONTINUE':
      return '직진';
    case 'SLIGHTLY_LEFT':
      return '왼쪽으로 약간';
    case 'SLIGHTLY_RIGHT':
      return '오른쪽으로 약간';
    case 'LEFT':
      return '좌회전';
    case 'RIGHT':
      return '우회전';
    case 'HARD_LEFT':
      return '왼쪽으로 크게';
    case 'HARD_RIGHT':
      return '오른쪽으로 크게';
    case 'UTURN_LEFT':
    case 'UTURN_RIGHT':
      return '유턴';
    case 'CIRCLE_CLOCKWISE':
    case 'CIRCLE_COUNTERCLOCKWISE':
      return exit.isEmpty ? '회전교차로 진입' : '회전교차로 $exit번 출구';
    case 'ELEVATOR':
      return '엘리베이터 이용';
    case 'ENTER_STATION':
      return entrance.isEmpty ? '역으로 들어가기' : '$entrance로 들어가기';
    case 'EXIT_STATION':
      return entrance.isEmpty ? '역에서 나가기' : '$entrance로 나가기';
    case 'FOLLOW_SIGNS':
      return '표지판 따라가기';
    default:
      return direction;
  }
}

/// 거리 문구. 10m 단위로 끊고, 그보다 짧으면 "잠시".
String _formatDistanceText(double meters) =>
    meters < 10 ? '잠시' : '${(meters / 10).round() * 10}m';

String _formatMovePhrase(double distanceMeters, {required bool bike}) {
  final verb = bike ? '주행' : '직진';
  return '${_formatDistanceText(distanceMeters)} $verb';
}

/// 현재 단계부터 이어지는 직진을 건너뛴 다음 실제 행동 단계(회전·횡단보도·출입구). 없으면 -1이다.
int findNextTurnStepIndex(List<WalkStep> steps, int stepIndex) {
  var j = stepIndex.clamp(0, steps.isEmpty ? 0 : steps.length - 1) + 1;
  while (j < steps.length && steps[j].isPlainStraight) {
    j++;
  }
  return j < steps.length ? j : -1;
}

/// 안내 문구를 만든다. stepRemainMeters 는 현재 단계의 남은 거리(도보·자전거), stepPassedMeters 는 그 단계의
/// 시작점에서 떨어진 거리, remainingStopCount 는 하차까지 남은 정거장 수(하차역 포함, 대중교통).
Instruction buildInstruction({
  required PlanRequest request,
  required int legIndex,

  /// 지금 따라가는 구간 목록(경로 이탈 재탐색으로 갈아 낀 구간이 들어 있다).
  required List<Leg> legs,
  int stepIndex = 0,
  double? stepRemainMeters,
  double stepPassedMeters = 0,
  int remainingStopCount = 0,
  String? nextStopName,

  /// 대중교통 구간에 들어왔지만 아직 타지 않았다(BoardingWait).
  bool waitingToBoard = false,
  String nextArrivals = '', // "다음 열차 3분 뒤 …"(NextArrivalBoard.describe)
  String landmark = '',
}) {
  final leg = legs[legIndex];
  // 화면용 next 에는 짧은 칸-문 표기가 붙고, 읽는 문장에는 붙이지 않는다(칸-문은 _formatFastExitPhrase 가 말로 읽는다).
  final next = _describeNextAction(request, legs, legIndex, withDoor: true);
  if (leg.transitLeg) {
    final ride = _buildTransitInstruction(
      request: request,
      legs: legs,
      legIndex: legIndex,
      next: next,
      boarded: !waitingToBoard,
      remainingStopCount: waitingToBoard
          ? leg.stops.length + 1
          : remainingStopCount,
      nextStopName: nextStopName,
    );
    return waitingToBoard
        ? _buildWaitInstruction(request, legs, legIndex, ride, nextArrivals)
        : ride;
  }
  return _buildWalkInstruction(
    request: request,
    leg: leg,
    legIndex: legIndex,
    next: next,
    stepIndex: stepIndex,
    stepRemainMeters: stepRemainMeters,
    stepPassedMeters: stepPassedMeters,
    landmark: landmark,
  );
}

/// 열차나 버스를 기다리는 동안의 문구. 읽는 문장은 탈 때의 안내(ride)와 같다. 한 정거장짜리 구간은 타고 나서 내릴 안내를 또 읽도록
/// 안내 시점을 탑승으로 둔다.
Instruction _buildWaitInstruction(
  PlanRequest request,
  List<Leg> legs,
  int legIndex,
  Instruction ride,
  String nextArrivals,
) {
  final leg = legs[legIndex];
  final from = resolveLegEndpointName(
    request,
    leg.fromName,
    leg.fromLatitude,
    leg.fromLongitude,
  );
  final to = resolveLegEndpointName(
    request,
    leg.toName,
    leg.toLatitude,
    leg.toLongitude,
  );
  final where = [
    if (leg.platform.isNotEmpty) leg.platformLabel,
    _formatFastExitShort(
      leg,
      transferAfter: _hasSubwayTransferAfter(legs, legIndex),
    ),
  ].where((text) => text.isNotEmpty).join(', ');
  final stopCount = leg.stops.length + 1;
  return Instruction(
    headline:
        '${leg.ridesRail ? formatStation(from) : from}에서 ${leg.label}${_formatHeadsignText(leg)} 타기',
    nextArrivals: nextArrivals,
    details: [
      if (where.isNotEmpty) where,
      '$stopCount정거장 뒤 ${leg.ridesRail ? formatStation(to) : to}에서 내리기',
    ],
    next: ride.next,
    utterance: ride.utterance,
    cueKey: 'L$legIndex:board',
  );
}

/// boarded 는 이미 타고 간다는 뜻이다.
Instruction _buildTransitInstruction({
  required PlanRequest request,
  required List<Leg> legs,
  required int legIndex,
  required String next,
  required bool boarded,
  required int remainingStopCount,
  required String? nextStopName,
}) {
  final leg = legs[legIndex];
  final to = resolveLegEndpointName(
    request,
    leg.toName,
    leg.toLatitude,
    leg.toLongitude,
  );
  final unit = leg.mode == 'BUS' ? '정류장' : '역';
  final ride = _describeRide(leg);
  final stopCount = leg.stops.length + 1; // 하차역 포함 전체 정거장 수
  final transferAfter = _hasSubwayTransferAfter(legs, legIndex);
  final fast = _formatFastExitPhrase(leg, transferAfter: transferAfter);
  final door = _formatFastExitShort(leg, transferAfter: transferAfter);
  if (remainingStopCount <= 1) {
    // 한 정거장짜리 구간은 탑승 안내 없이 바로 여기로 오므로 무엇을 타는지(와 빠른 하차 칸-문)도 함께 읽는다.
    final boards = stopCount <= 1 && !boarded;
    final head = boards ? '${_appendObjectParticle(ride)} 타고 ' : '';
    final board = boards && fast.isNotEmpty ? '$fast. ' : '';
    return Instruction(
      headline: '다음 $unit에서 내리세요',
      details: [to, if (stopCount <= 1 && door.isNotEmpty) door],
      next: next,
      utterance:
          '$head다음 $unit에서 내리세요. $board${_describeNextAction(request, legs, legIndex)}',
      cueKey: 'L$legIndex:alight',
    );
  }
  return Instruction(
    headline: '$remainingStopCount정거장 뒤 $to에서 내리기',
    details: [
      if (nextStopName != null) '다음 정차 $nextStopName',
      if (door.isNotEmpty) door,
    ],
    next: next,
    // 탑승 안내는 구간에 들어올 때 한 번만 읽는다. 문장의 정거장 수는 구간 전체 값이라 역을 지나도 바뀌지 않는다.
    utterance:
        '${_appendObjectParticle(ride)} 타고 $stopCount정거장 뒤 $to에서 내리세요${fast.isEmpty ? '' : '. $fast'}',
    cueKey: 'L$legIndex:board',
  );
}

Instruction _buildWalkInstruction({
  required PlanRequest request,
  required Leg leg,
  required int legIndex,
  required String next,
  required int stepIndex,
  required double? stepRemainMeters,
  required double stepPassedMeters,
  required String landmark,
}) {
  final to = resolveLegEndpointName(
    request,
    leg.toName,
    leg.toLatitude,
    leg.toLongitude,
  );
  if (leg.steps.isEmpty) {
    final minutes = (leg.durationSeconds / 60).round();
    final text = '$to까지 ${leg.label} $minutes분';
    return Instruction(
      headline: text,
      next: next,
      utterance: text,
      cueKey: 'L$legIndex:walk',
    );
  }
  return _buildStepInstruction(
    leg: leg,
    legIndex: legIndex,
    to: to,
    next: next,
    stepIndex: stepIndex,
    stepRemainMeters: stepRemainMeters,
    stepPassedMeters: stepPassedMeters,
    landmark: landmark,
  );
}

Instruction _buildStepInstruction({
  required Leg leg,
  required int legIndex,
  required String to,
  required String next,
  required int stepIndex,
  required double? stepRemainMeters,
  required double stepPassedMeters,
  required String landmark,
}) {
  final i = stepIndex.clamp(0, leg.steps.length - 1);
  final step = leg.steps[i];
  final bike = leg.mode == 'BICYCLE';
  // 다음 회전이나 횡단보도까지 이어지는 직진 단계들은 한 안내로 합친다(OTP 는 길 이름·종류가 바뀔 때마다 CONTINUE 를 낸다).
  final turnIndex = findNextTurnStepIndex(leg.steps, i);
  final aheadMeters = leg.steps
      .sublist(i + 1, turnIndex < 0 ? null : turnIndex)
      .fold(0.0, (meters, straight) => meters + straight.distanceMeters);
  final liveMeters = (stepRemainMeters ?? step.distanceMeters) + aheadMeters;
  final fixedMeters = step.distanceMeters + aheadMeters;
  final lead = _formatActionLead(step);
  final hasCrossed = step.crosswalk && stepPassedMeters > _crosswalkMeters;
  final liveLead = hasCrossed ? '' : lead;
  if (turnIndex < 0) {
    return Instruction(
      headline:
          '$liveLead${_formatMovePhrase(liveMeters, bike: bike)} 하면 $to 도착',
      next: next,
      utterance: '$lead${_formatMovePhrase(fixedMeters, bike: bike)} 하면 $to 도착',
      cueKey: 'L$legIndex:arrive',
    );
  }
  final after = leg.steps[turnIndex];
  final turn = after.crosswalk
      ? '횡단보도 건너기'
      : _formatTurnPhrase(
          after.direction,
          entrance: after.entrance,
          exit: after.exit,
        );
  final cue = landmark.isEmpty ? turn : '$landmark 근처에서 $turn';
  return Instruction(
    headline: '$liveLead${_formatMovePhrase(liveMeters, bike: bike)} 후 $cue',
    next: next,
    utterance: '$lead${_formatMovePhrase(fixedMeters, bike: bike)} 후 $cue',
    cueKey: 'L$legIndex:T$turnIndex', // 같은 회전을 향하는 동안은 단계가 바뀌어도 같은 안내다
  );
}

/// 현재 단계가 그 자리에서 하는 동작(횡단보도·출입구·엘리베이터)이면 문장 앞에 붙일 말.
String _formatActionLead(WalkStep step) {
  if (step.crosswalk) return '횡단보도를 건너 ';
  switch (step.direction) {
    case 'EXIT_STATION':
      return step.entrance.isEmpty ? '역에서 나가서 ' : '${step.entrance}로 나가서 ';
    case 'ENTER_STATION':
      return step.entrance.isEmpty ? '역으로 들어가서 ' : '${step.entrance}로 들어가서 ';
    case 'ELEVATOR':
      return '엘리베이터를 타고 ';
    default:
      return '';
  }
}

String _formatHeadsignText(Leg leg) =>
    leg.headsign.isEmpty ? '' : ' ${leg.headsign} 방면';

/// "1번 승강장에서 1호선 광운대 방면".
String _describeRide(Leg leg) {
  final platform = leg.platform.isEmpty ? '' : '${leg.platformLabel}에서 ';
  return '$platform${leg.label}${_formatHeadsignText(leg)}';
}

/// 목적격 조사를 붙인다("2호선을"·"버스 402를"). 받침이 있으면 을, 없으면 를. 숫자는 읽는 소리로 가린다.
String _appendObjectParticle(String word) {
  if (word.isEmpty) return word;
  return '$word${_hasFinalConsonant(word) ? '을' : '를'}';
}

/// 마지막 글자를 읽을 때 받침이 있는지. 숫자는 읽는 소리로 가린다.
bool _hasFinalConsonant(String word) {
  final codeUnit = word.codeUnitAt(word.length - 1);
  if (codeUnit >= 0xAC00 && codeUnit <= 0xD7A3) {
    return (codeUnit - 0xAC00) % 28 != 0;
  }
  if (codeUnit >= 0x30 && codeUnit <= 0x39) {
    return '013678'.contains(String.fromCharCode(codeUnit)); // 영·일·삼·육·칠·팔
  }
  return false;
}

/// 내린 뒤 지하철로 환승하면 환승통로 설비를, 아니면 출구 쪽 설비를 고르고 그 종류가 없으면 첫 설비를 쓴다. 고른 설비에
/// 이름이나 칸-문이 없으면 null.
FastExitFacility? _selectFastExit(Leg leg, {required bool transferAfter}) {
  if (leg.fastExit.isEmpty) return null;
  final facility = leg.fastExit.firstWhere(
    (candidate) => candidate.name.startsWith('환승통로') == transferAfter,
    orElse: () => leg.fastExit.first,
  );
  return facility.doors.isEmpty || facility.name.isEmpty ? null : facility;
}

/// 탑승 안내에 붙일 빠른 하차 문장("에스컬레이터와 가까운 3번 칸 3번 문이나 8번 칸 1번 문 쪽에서 타세요").
/// 칸-문은 앞에서 두 개까지 읽는다. 자료가 없으면 빈 문자열.
String _formatFastExitPhrase(Leg leg, {required bool transferAfter}) {
  final facility = _selectFastExit(leg, transferAfter: transferAfter);
  if (facility == null) return '';
  final doors = facility.doors.take(2).map(_formatDoorText).toList();
  final doorsText = doors.length == 1
      ? doors[0]
      : '${doors[0]}${_hasFinalConsonant(doors[0]) ? '이나' : '나'} ${doors[1]}';
  return '${facility.name}${_hasFinalConsonant(facility.name) ? '과' : '와'} 가까운 $doorsText 쪽에서 타세요';
}

/// 화면·알림에 넣을 짧은 빠른 하차 표기("에스컬레이터 3-3, 8-1 쪽 탑승"). 칸-문은 앞에서 두 개까지. 자료가 없으면
/// 빈 문자열.
String _formatFastExitShort(Leg leg, {required bool transferAfter}) {
  final facility = _selectFastExit(leg, transferAfter: transferAfter);
  if (facility == null) return '';
  return '${facility.name} ${facility.doors.take(2).join(', ')} 쪽 탑승';
}

/// 백엔드 칸-문 표기를 읽는 말로 바꾼다. "3-3" → "3번 칸 3번 문", "3-2,3-3 사이" → "3번 칸 2번 문과 3번 칸 3번 문 사이".
String _formatDoorText(String door) {
  if (door.endsWith('사이')) {
    final ends = door
        .substring(0, door.length - 2)
        .trim()
        .split(',')
        .map((part) => part.trim())
        .toList();
    if (ends.length == 2 && ends.every((end) => end.split('-').length == 2)) {
      return '${_formatDoorText(ends[0])}과 ${_formatDoorText(ends[1])} 사이';
    }
  }
  final parts = door.split('-');
  return parts.length == 2 ? '${parts[0]}번 칸 ${parts[1]}번 문' : door;
}

/// legIndex 대중교통 구간에서 내린 뒤 지하철·철도로 갈아타는지(바로 이어지거나 도보 하나를 사이에 두고).
bool _hasSubwayTransferAfter(List<Leg> legs, int legIndex) {
  for (var k = legIndex + 1; k < legs.length && k <= legIndex + 2; k++) {
    final leg = legs[k];
    if (leg.transitLeg) return leg.ridesRail;
    if (leg.mode != 'WALK') return false;
  }
  return false;
}

/// 이 구간 다음에 할 일. 환승·하차 후 출구·대여·반납·도착. withDoor 면 탑승·환승 뒤에 빠른 하차 칸-문 표기를 붙인다.
String _describeNextAction(
  PlanRequest request,
  List<Leg> legs,
  int legIndex, {
  bool withDoor = false,
}) {
  if (legIndex + 1 >= legs.length) return '도착 · ${request.destination.name}';
  final next = legs[legIndex + 1];
  final to = resolveLegEndpointName(
    request,
    next.toName,
    next.toLatitude,
    next.toLongitude,
  );
  if (next.transitLeg) {
    return _describeBoarding(
      legs[legIndex].transitLeg ? '환승' : '탑승',
      request,
      legs,
      legIndex + 1,
      withDoor: withDoor,
    );
  }
  if (next.mode == 'BICYCLE') {
    return '${next.rentedBike ? '따릉이 대여' : '자전거 타기'} · $to';
  }
  if (legs[legIndex].mode == 'BICYCLE') {
    return '${legs[legIndex].rentedBike ? '따릉이 반납' : '자전거 세우기'} · $to';
  }
  if (legs[legIndex].transitLeg) {
    // 내린 뒤 도보가 다음 탑승으로 이어지면(역 안 환승 통로·정류장 간 도보) 환승으로 안내한다.
    if (legIndex + 2 < legs.length && legs[legIndex + 2].transitLeg) {
      return _describeBoarding(
        '환승',
        request,
        legs,
        legIndex + 2,
        withDoor: withDoor,
      );
    }
    // 출구 안내는 역 출입구를 실제로 지날 때만 한다(버스 정류장에는 출구가 없다).
    final exit = _findFirstEntrance(next.steps);
    if (exit != null) return '내려서 $exit로 나가기';
  }
  return '$to까지 ${next.label}';
}

/// rideIndex 구간에 타는 문구("환승 · 2호선 잠실 방면 · 강남"). withDoor 면 빠른 하차 칸-문 표기를 붙인다.
String _describeBoarding(
  String verb,
  PlanRequest request,
  List<Leg> legs,
  int rideIndex, {
  required bool withDoor,
}) {
  final ride = legs[rideIndex];
  final board = resolveLegEndpointName(
    request,
    ride.fromName,
    ride.fromLatitude,
    ride.fromLongitude,
  );
  final door = withDoor
      ? _formatFastExitShort(
          ride,
          transferAfter: _hasSubwayTransferAfter(legs, rideIndex),
        )
      : '';
  return [
    verb,
    '${ride.label}${_formatHeadsignText(ride)}',
    ride.platform.isEmpty ? board : '$board ${ride.platformLabel}',
    if (door.isNotEmpty) door,
  ].join(' · ');
}

/// 도보 단계에서 처음 만나는 역 출입구 이름(없으면 null).
String? _findFirstEntrance(List<WalkStep> steps) {
  for (final step in steps) {
    if (step.entrance.isNotEmpty) return step.entrance;
  }
  return null;
}
