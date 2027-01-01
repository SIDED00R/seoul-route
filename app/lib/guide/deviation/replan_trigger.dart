import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';

import '../../api_client.dart';
import '../../plan/plan_request.dart';
import '../progress/boarding_wait.dart';
import '../progress/leg_tracker.dart';
import '../sensing/activity_classifier.dart';
import '../sensing/underground_detector.dart';
import 'leg_replanner.dart';
import 'route_deviation.dart';
import 'station_entry.dart';
import 'surface_train.dart';

/// 계획과 다르게 움직였는지 판정하고, 그러면 무엇을 다시 찾을지(Replan) 돌려준다. 다시 찾지 않아도 되면 null 이다. 여러 판정이 한
/// 표본에서 겹치지 않게 부르는 쪽이 하나씩 부르고, 받은 것을 찾기 시작하면 다음 판정에는 paused 를 넘긴다.
class ReplanTrigger {
  ReplanTrigger(
    ApiClient api,
    PlanRequest request, {
    required this._tracker,
    required this._replanner,
    required this._wait,
    required this._activity,
    required UndergroundDetector underground,
  }) : _deviation = RouteDeviationDetector(
         _tracker,
         hasVia: request.via.isNotEmpty,
       ),
       _stationEntry = request.via.isEmpty
           ? StationEntryDetector(
               api,
               _tracker,
               underground,
               destination: LatLng(
                 request.destination.latitude,
                 request.destination.longitude,
               ),
             )
           : null,
       _surfaceTrain = request.via.isEmpty
           ? SurfaceTrainDetector(api, _tracker)
           : null;

  final LegTracker _tracker;
  final LegReplanner _replanner;
  final BoardingWait _wait;
  final ActivityClassifier _activity;
  final RouteDeviationDetector _deviation;

  /// 경유지가 있는 안내는 지금이 어느 경유지 앞인지 알 수 없어 남은 여정을 다시 찾지 못하므로 보지 않는다.
  final StationEntryDetector? _stationEntry;
  final SurfaceTrainDetector? _surfaceTrain;

  /// 구간에 들어왔을 때 부른다. 인자는 RouteDeviationDetector.startLeg 와 같다.
  void startLeg(
    DateTime at, {
    required LatLng? here,
    required bool trustBoard,
  }) => _deviation.startLeg(at, here: here, trustBoard: trustBoard);

  void observePressure(double pressureHpa, DateTime at) =>
      _stationEntry?.observePressure(pressureHpa, at);

  void observePosition(LatLng here, double accuracyMeters, DateTime at) =>
      _stationEntry?.observePosition(here, accuracyMeters, at);

  /// 표본이 계획한 경로를 벗어난 것인지.
  Replan? checkDeviation(
    Position position,
    DateTime at, {
    required bool paused,
  }) {
    final deviation = _deviation.update(
      position,
      at,
      paused: paused,
      riding:
          _wait.approaching ||
          (_surfaceTrain?.isRiding ?? false) ||
          _tracker.isRiding(_activity.resolveRidingActivity(at)),
      below: _stationEntry?.mayBeInStation(at) ?? false,
    );
    final from = LatLng(position.latitude, position.longitude);
    return switch (deviation) {
      RouteDeviation.none => null,
      RouteDeviation.offWalkRoute => _replanner.buildLegReplan(from),
      RouteDeviation.walkedAway => _replanner.buildAlightedReplan(from),
      RouteDeviation.otherTrain => _replanner.buildOnBoardReplan(from),
      RouteDeviation.bikeReturned => _replanner.buildBikeReturnReplan(from),
    };
  }

  /// 계획에 없는 역에 열차를 타러 들어갔으면 그 역에서 타는 경로로 다시 찾는다.
  Replan? checkStationEntry(DateTime at, {required bool paused}) {
    if (paused) return null;
    final station = _stationEntry?.findEntered(
      at,
      // 버스 구간에서는 이동 속도로 정한 탈것도 본다. 걷는 구간까지 보면 버스에서 내린 뒤 2분 동안 판정하지 못한다.
      riding:
          _tracker.isRiding(_activity.resolveRidingActivity(at)) ||
          (_tracker.current.transitLeg && _activity.current == 'vehicle'),
    );
    return station == null
        ? null
        : _replanner.buildEnteredStationReplan(station);
  }

  /// 계획에 없는 역에서 타는 경로로 바꾼 뒤 타지 않고 지상으로 나왔으면 그 자리에서 다시 찾는다.
  Replan? checkStationExit(
    LatLng here,
    double accuracyMeters,
    DateTime at, {
    required bool paused,
  }) {
    if (paused) return null;
    final left = _stationEntry?.hasLeftUnboarded(
      _replanner.enteredBoarding,
      accuracyMeters,
      at,
      waiting: _wait.waiting,
    );
    return left == true ? _replanner.buildLeftStationReplan(here) : null;
  }

  /// 계획에 없는 지상 열차를 타고 가면 그 열차에서 이어 가는 경로로 다시 찾는다. 다시 찾는 중(paused)에도 표본은 모은다.
  Replan? checkSurfaceTrain(
    LatLng here,
    double accuracyMeters,
    DateTime at, {
    required bool paused,
  }) {
    final riding = _surfaceTrain?.update(
      here,
      accuracyMeters,
      at,
      paused: paused,
    );
    return riding == true ? _replanner.buildOnBoardReplan(here) : null;
  }

  /// 다시 찾기가 실패했거나 결과가 없어 원래 경로로 이어 갈 때 도보 이탈을 처음부터 다시 센다.
  void restartWalkCount() => _deviation.restartWalkCount();

  /// replan 의 결과로 갈아 끼웠다.
  void markReplanned(Replan replan) {
    _deviation.markReplanned(approach: replan.approach);
    if (replan.plan.originOnBoard) _surfaceTrain?.markReplanned();
  }
}
