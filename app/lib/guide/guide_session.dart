import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_activity_recognition/flutter_activity_recognition.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import '../departure/departure_alarm.dart';
import '../display_format.dart';
import '../failure_message.dart';
import '../geometry.dart';
import '../itinerary/itinerary.dart';
import '../plan/plan_request.dart';
import '../settings/settings_store.dart';
import 'deviation/leg_replanner.dart';
import 'deviation/replan_trigger.dart';
import 'guide_overlay.dart';
import 'guide_sensors.dart';
import 'guide_store.dart';
import 'instruction/instruction.dart';
import 'instruction/next_arrival_board.dart';
import 'instruction/turn_landmarks.dart';
import 'instruction/via_stay.dart';
import 'progress/arrival_detector.dart';
import 'progress/boarding_wait.dart';
import 'progress/leg_tracker.dart';
import 'progress/step_tracker.dart';
import 'progress/stop_tracker.dart';
import 'sensing/activity_classifier.dart';
import 'sensing/building_exit_recorder.dart';
import 'sensing/station_ground_pressure.dart';
import 'sensing/underground_detector.dart';
import 'sensing/vehicle_motion.dart';
import 'status_notification.dart';
import 'trace/trace_sample.dart';
import 'trace/trace_uploader.dart';
import 'trace/unsent_traces.dart';
import 'voice/cue_announcer.dart';
import 'voice/voice_speaker.dart';

/// 안내 한 번의 상태. 센서(GuideSensors)가 준 값으로 구간을 따라가며 음성·알림창·미니 지도·궤적 업로드를 맞춘다. 화면과 떨어져
/// 있어 안내 화면을 닫아도 살아 있고 다른 경로를 찾아보는 동안에도 안내가 이어진다. 끝내는 것은 end() 뿐이다.
/// 화면은 이 객체를 듣기만 하고(ChangeNotifier) 지도·버튼만 그린다.
class GuideSession extends ChangeNotifier {
  GuideSession({
    required this.api,
    required this.request,
    required this.itinerary,
    this.speak,
    this.store = const GuideStore(),
    DateTime Function()? clock,
  }) : _clock = clock,
       _isResumed = false,
       _resumedTripId = null,
       startedAt = (clock ?? DateTime.now)() {
    // 첫 구간의 시각은 건물 밖에 나온 때라, 지금 나서면 밖에 나올 시각과 견줘 늦은 만큼을 잡는다.
    tracker = LegTracker(
      itinerary.legs,
      now: _readClock().add(Duration(seconds: request.originBuildingSeconds)),
    );
    _stay = ViaStay(tracker, _readClock);
    _initializeTrackers();
  }

  /// 디스크에 남겨 둔 안내를 이어받는다(앱이 죽었다 다시 켜진 경우). 저장된 trip 이 있으면 거기에 이어 올린다.
  GuideSession.resume(
    GuideSnapshot snapshot, {
    required this.api,
    this.speak,
    this.store = const GuideStore(),
  }) : request = snapshot.request,
       itinerary = snapshot.itinerary,
       _clock = null,
       _isResumed = true,
       _resumedTripId = snapshot.tripId,
       startedAt = snapshot.startedAt {
    tracker = LegTracker.resume(
      snapshot.legs,
      index: snapshot.legIndex,
      shift: snapshot.shift,
    );
    _stay = ViaStay(tracker, _readClock, until: snapshot.stayUntil);
    _replanner.replannedEnd = snapshot.arrival;
    _initializeTrackers();
  }

  void _initializeTrackers() {
    _legIndex = tracker.index;
    _steps = _createStepTracker(tracker.current);
    _stops = StopTracker(
      tracker.current,
      tracker.currentPoints,
      shift: tracker.shift,
    );
    _remainingStopCount = tracker.current.transitLeg
        ? tracker.current.stops.length + 1
        : 0;
    _wait.enter(
      tracker.current,
      riding: false,
      at: _readClock(),
      mayHaveBoarded: _isResumed,
      shift: tracker.shift,
    );
    _replanTrigger.startLeg(_readClock(), here: null, trustBoard: false);
    _instruction = _buildInstruction();
  }

  /// 위치가 아예 끊기는 지하에서도 시간표로 구간을 넘기려고 이 간격으로 한 번씩 본다.
  static const tickInterval = Duration(seconds: 10);

  static const _noVoiceStatus = '안내 중 · 음성 엔진 없음';
  static const _noPositionStatus = '위치를 받지 못하고 있습니다. 기기의 위치 설정을 확인하세요.';

  /// 이동 기록을 보내지 못한 채 안내를 끝냈을 때 알리는 말.
  static const unsentNotice = '이동 기록은 다음에 앱을 열 때 서버로 보냅니다';

  /// 탈 역이나 정류장에서 이 안으로 걸어오면 다음 차가 오는 시간을 보여 준다.
  static const _nearBoardingMeters = 500.0;

  /// 다시 찾기에 쓰는 위치의 나이. 위치 요청 간격보다 길고, 지하철이 역 사이에서 위치를 잃는 시간보다 짧다.
  static const _searchPositionMaxAge = Duration(seconds: 20);

  /// 다시 찾기에 쓰는 위치의 오차. 지하 역에 섰을 때도 이만큼 벌어지곤 한다.
  static const _searchAccuracyMaxMeters = 100.0;

  final ApiClient api;
  final PlanRequest request;
  final Itinerary itinerary;

  /// 음성 안내 발화. 기본은 설정에서 고른 목소리(CueAnnouncer.openVoice)이고 테스트에서 바꿔 끼운다.
  final Speak? speak;

  /// 진행 중인 안내를 디스크에 남기는 곳. 앱이 죽어도 다시 켤 때 이어받는다.
  final GuideStore store;
  final DateTime Function()? _clock;

  final bool _isResumed;

  /// 이어받은 안내의 서버 trip. 아직 열지 않았으면 null.
  final String? _resumedTripId;

  /// 안내를 시작한 시각. 디스크에 같이 남겨, 되살릴 때 너무 오래된 안내를 거른다.
  final DateTime startedAt;

  /// 지금 어느 구간인가. 화면이 경로선·현재 구간을 그릴 때 읽는다.
  late final LegTracker tracker;

  /// 마지막으로 들어온 구간의 번호.
  late int _legIndex;
  late StepTracker _steps;
  late StopTracker _stops;
  late Instruction _instruction;
  late int _remainingStopCount;
  final GuideStatusNotification _statusNotification = GuideStatusNotification();
  final GuideSensors _sensors = GuideSensors();
  final ActivityClassifier _activity = ActivityClassifier();
  final VehicleMotionDetector _motion = VehicleMotionDetector();
  final UndergroundDetector _underground = UndergroundDetector();
  late final StationGroundPressure _stationGround = StationGroundPressure(
    api,
    _readClock,
  );

  /// 이어받은 안내는 건물을 나온 뒤일 수 있어 재지 않는다.
  late final BuildingExitRecorder? _buildingExit = _isResumed
      ? null
      : BuildingExitRecorder(
          api,
          request.origin,
          plannedStart: DateTime.tryParse(itinerary.start),
        );
  final BoardingWait _wait = BoardingWait();
  late final NextArrivalBoard _nextArrivals = NextArrivalBoard(api, _readClock);
  final ArrivalDetector _arrival = ArrivalDetector();

  /// 위치 샘플을 서버에 올린다.
  late final TraceUploader uploader = TraceUploader(
    api: api,
    tripId: _resumedTripId,
    onTripOpened: _persist,
  );

  /// 경유지 체류. 체류하는 동안 구간 넘김·경로 이탈 재탐색·목적지 도착 판정을 하지 않고 체류 문구를 보여 준다. 시각이 되거나
  /// endStay 를 부르면 다음 구간 안내로 돌아간다.
  late final ViaStay _stay;
  late final CueAnnouncer _voice = CueAnnouncer(speak: speak);
  late final LegReplanner _replanner = LegReplanner(
    request: request,
    tracker: tracker,
    voice: _voice,
    readClock: _readClock,
  );
  late final ReplanTrigger _replanTrigger = ReplanTrigger(
    api,
    request,
    tracker: tracker,
    replanner: _replanner,
    wait: _wait,
    activity: _activity,
    underground: _underground,
  );
  late final DateTime? _plannedEnd = DateTime.tryParse(itinerary.end);
  Timer? _ticker; // 안내가 켜져 있는 동안에만 있다
  bool _activityOn = false;
  (String, String)? _rawActivity;
  LatLng? _here;
  DateTime? _hereAt; // _here 를 받은 시각
  double? _accuracyMeters;
  int _sampleCount = 0;
  String _status = '준비 중…';
  bool _ending = false; // 목적지에 닿았거나 종료를 눌렀다. 되돌리지 않는다
  Future<Map<String, dynamic>?>? _endResult;
  bool _rerouting = false;
  bool _ended = false;
  bool _closed = false;
  bool _overlayEnabled = false;
  late final TurnLandmarks _landmarks = TurnLandmarks(api);

  Instruction get instruction => _instruction;
  LatLng? get here => _here;
  double? get accuracyMeters => _accuracyMeters;
  int get sampleCount => _sampleCount;
  String get status => _status;
  bool get ending => _ending;

  /// 안내가 끝났거나 시작하지 못했다. 홈의 현재 안내는 이때 사라진다.
  bool get ended => _ended;

  /// 앞뒤 구간으로 옮길 수 있다.
  bool get canChangeLeg => !_ending && !_ended;

  /// 경유지에서 머무는 중이다. 안내 화면은 이때 "지금 출발" 버튼을 보여 준다.
  bool get staying => _stay.until != null;
  DateTime? get stayUntil => _stay.until;
  bool get activityOn => _activityOn;

  /// 대중교통 구간에서 아직 열차나 버스를 기다리는 중이다.
  bool get waitingToBoard => !staying && _wait.waiting;

  /// 기다리거나 곧 탈 열차나 버스의 도착 문구("다음 열차 3분 뒤 …"). 없으면 빈 문자열.
  String get nextArrivals => _nextArrivals.describe();
  String get activity => _activity.current;

  /// 구간 수단과 감지된 활동이 다르다(그 동안의 샘플은 속도 학습에서 빠진다).
  bool get activityMismatch =>
      _activityOn &&
      ActivityClassifier.isMismatch(tracker.mode, _activity.current);

  /// 도착 예정 시각. 남은 여정을 통째로 다시 찾았으면 그 여정의 도착 시각이 기준이고, 놓친 열차만큼 밀린 시간
  /// (LegTracker.shift)을 더한다.
  DateTime? get arrival =>
      (_replanner.replannedEnd ?? _plannedEnd)?.add(tracker.shift);

  /// 남은 시간(분). 도착 예정 시각까지 남은 값이다.
  int get remainMinutes {
    final at = arrival;
    if (at == null) return 0;
    final leftSeconds = at.difference(_readClock()).inSeconds;
    return leftSeconds <= 0 ? 0 : (leftSeconds / 60).round();
  }

  DateTime _readClock() => (_clock ?? DateTime.now)();

  /// 위치 권한·스트림·기압 센서·음성·활동 인식을 켠다. 서버에 닿지 않아도 시작한다. 위치를 쓸 수 없으면 status 에 이유가 남고
  /// 세션은 끝난 상태(ended)가 된다. 같은 여정으로 다시 시작하면 새 세션을 만든다.
  Future<void> start() async {
    final problem = await GuideSensors.findLocationProblem();
    if (_closed) return;
    if (problem != null) {
      _set(() {
        _status = problem;
        _ended = true;
      });
      return;
    }
    unawaited(DepartureAlarms.instance.cancelDeparted(itinerary));
    // 거부해도 안내는 계속한다(알림창에 안내 알림만 안 뜬다).
    await requestNotificationPermission();
    if (_closed || _ending) return;
    // 위치 포그라운드 서비스는 앱이 백그라운드로 간 뒤에는 시작되지 않는다(Android 12+,
    // ForegroundServiceStartNotAllowedException). 서버를 기다리기 전에 스트림을 연다.
    _sensors.listenPosition(
      _onPosition,
      onLost: () => _set(() => _status = _noPositionStatus),
    );
    uploader.start();
    _ticker = Timer.periodic(tickInterval, (_) => _onTick());
    _persist();
    _set(() => _status = '안내 중');
    unawaited(_refreshNextArrivals());
    _sensors.listenPressure(_onPressure);
    await _prefetchFirstLandmarks();
    if (_closed || _ended) return;
    // 되살린 안내의 체류가 이미 끝났으면 지난 체류 문구를 읽기 전에 끝낸다(음성은 아직 꺼져 있다).
    if (_stay.isOver(_readClock())) endStay();
    _instruction = _buildInstruction();
    await _voice.start(_startVoice);
    await _startActivity();
    await refreshOverlaySetting();
  }

  /// 첫 발화부터 랜드마크를 쓰되 2초만 기다린다. 늦게 도착한 결과는 진행 중인 안내에 비동기로 반영하고, 실패하면 거리 안내로
  /// 계속한다.
  Future<void> _prefetchFirstLandmarks() async {
    final landmarks = _landmarks.prefetch(tracker.current, _steps.index);
    try {
      await landmarks.timeout(const Duration(seconds: 2));
    } on TimeoutException {
      unawaited(_refreshLandmarks(landmarks));
    }
  }

  /// 활동 인식은 있으면 좋은 것이라 켜지 못해도 안내는 계속한다(샘플의 activity 만 빠진다).
  Future<void> _startActivity() async {
    final started = await _sensors.listenActivity(
      _onActivity,
      isAbandoned: () => _closed || _ended,
    );
    if (started) _set(() => _activityOn = true);
  }

  /// 미니 지도 설정(켜짐·진하기)을 저장소에서 다시 읽어 이 안내에 바로 반영한다. 안내 시작 때와, 안내 중 설정 화면이
  /// 저장한 뒤에 부른다.
  Future<void> refreshOverlaySetting() async {
    _overlayEnabled = await SettingsStore.loadOverlayGuide();
    final overlayOpacity = await SettingsStore.loadOverlayOpacity();
    if (_closed || _ended) return;
    await GuideOverlayPlatform.setEnabled(
      _overlayEnabled,
      opacity: overlayOpacity,
    );
    _updateOverlay();
  }

  /// 음성 안내 설정(켜짐·목소리)을 저장소에서 다시 읽어 이 안내에 바로 반영한다. 이미 읽은 안내는 새 목소리로 다시
  /// 읽지 않는다.
  Future<void> refreshVoiceSetting() => _voice.restart(() async {
    if (_closed || _ending || _ended) return;
    await _startVoice();
  });

  /// 음성 안내 준비. 설정이 꺼져 있거나 폰에 쓸 수 있는 음성 엔진이 없으면 소리 없이 진행한다.
  Future<void> _startVoice() async {
    if (speak != null) {
      _voice.enable();
    } else {
      if (!await SettingsStore.loadVoiceGuide()) return;
      final opened = await _voice.openVoice(
        await SettingsStore.loadVoiceId(),
        isAbandoned: () => _closed || _ended,
      );
      if (_closed || _ended) return;
      if (!opened) {
        // 위치를 못 받는 이유가 남아 있으면 그것이 먼저다.
        if (_status != _noPositionStatus) _set(() => _status = _noVoiceStatus);
        return;
      }
      // 음성 엔진이 없던 안내에 읽을 목소리가 생겼다.
      if (_status == _noVoiceStatus) _set(() => _status = '안내 중');
    }
    if (_ending) return; // 준비하는 동안 종료를 눌렀다
    await _voice.say(_instruction.utterance, cueKey: _instruction.cueKey);
  }

  void _onActivity(Activity activity) {
    if (_closed) return;
    final type = activity.type.name, confidence = activity.confidence.name;
    _rawActivity = (type, confidence);
    _activity.observe(type, confidence, _readClock());
  }

  void _onPressure(double pressureHpa) {
    final at = _readClock();
    _underground.observePressure(pressureHpa, at);
    _replanTrigger.observePressure(pressureHpa, at);
    _buildingExit?.observePressure(pressureHpa, at);
  }

  void _onPosition(Position position) {
    if (_closed || _ending) return;
    if (_status == _noPositionStatus) _status = '안내 중';
    final at = _readClock();
    // 자전거는 탈것 속도로 달릴 수 있어 자전거 구간에서는 보지 않는다.
    if (tracker.mode != 'bicycle' &&
        _motion.update(
          latitude: position.latitude,
          longitude: position.longitude,
          accuracyMeters: position.accuracy,
          at: at,
        )) {
      _activity.observeVehicleMotion(at);
    }
    _activity.settle(at);
    final here = LatLng(position.latitude, position.longitude);
    _observeGroundLevel(here, position.accuracy, at);
    if (_stay.isOver(at)) endStay();
    final refreshLandmarks = _advance(position, at);
    if (_wait.update(here, position.accuracy, at)) _stops.observeWaiting(at);
    _followNextRide(at);
    _replanOnUnplannedRail(here, position.accuracy, at);
    _remainingStopCount = _countRemainingStops(position, at);
    _uploadSample(position);
    _here = here;
    _hereAt = at;
    _accuracyMeters = position.accuracy;
    _sampleCount++;
    unawaited(_refreshNextArrivals());
    _instruction = _buildInstruction();
    _announce();
    _notify();
    if (refreshLandmarks) unawaited(_refreshLandmarks());
    _checkArrived(position);
  }

  int _countRemainingStops(Position position, DateTime at) =>
      tracker.current.transitLeg
      ? _stops.countRemainingStops(
          position.latitude,
          position.longitude,
          position.accuracy,
          at,
        )
      : 0;

  /// 위치 표본으로 구간이나 도보 안내 단계를 넘기고 이탈을 판정한다. 도보 단계가 넘어가 랜드마크를 다시 받아야 하면 true.
  bool _advance(Position position, DateTime at) {
    var refreshLandmarks = false;
    // 경유지에서 머무는 동안은 둘러보는 위치로 구간을 넘기지 않는다.
    if (!staying &&
        tracker.update(
          position.latitude,
          position.longitude,
          accuracyMeters: position.accuracy,
          now: at,
          activity: _activity.resolveRidingActivity(at),
        )) {
      _enterLeg(arrived: !tracker.boardedByPosition);
    } else {
      // 경유지 체류 중이거나 대중교통에서 내리기 전(탈것 안)에는 위치로 도보 안내 단계를 넘기지 않는다.
      if (!staying &&
          !tracker.isRiding(_activity.resolveRidingActivity(at)) &&
          _steps.update(
            position.latitude,
            position.longitude,
            accuracyMeters: position.accuracy,
          )) {
        refreshLandmarks = true;
      }
      _startReplan(
        _replanTrigger.checkDeviation(position, at, paused: _replanPaused),
      );
    }
    return refreshLandmarks;
  }

  void _uploadSample(Position position) {
    uploader.add(
      TraceSample(
        timestamp: position.timestamp,
        latitude: position.latitude,
        longitude: position.longitude,
        accuracyMeters: position.accuracy,
        mode: tracker.mode,
        activity: _activityOn ? _activity.current : null,
        activityRaw: _rawActivity?.$1,
        activityConfidence: _rawActivity?.$2,
        pressureHpa: _underground.pressureHpa,
      ),
    );
  }

  /// 마지막 구간에서 목적지에 닿았으면 사용자가 누르지 않아도 끝낸다. 경유지 체류 중이거나 대중교통에서 내리기 전
  /// (탈것 안)에는 판정하지 않는다.
  void _checkArrived(Position position) {
    if (!tracker.isLast ||
        _ending ||
        _ended ||
        staying ||
        tracker.isRiding(_activity.resolveRidingActivity(_readClock()))) {
      return;
    }
    final leg = tracker.current;
    if (!_arrival.update(
      measureDistanceMeters(
        position.latitude,
        position.longitude,
        leg.toLatitude,
        leg.toLongitude,
      ),
      position.accuracy,
    )) {
      return;
    }
    unawaited(_endOnArrival());
  }

  /// 도착을 알리고 안내를 끝낸다. 도착을 읽는 동안 들어온 표본은 쓰지 않는다.
  Future<void> _endOnArrival() async {
    _ending = true;
    await _voice.say('목적지에 도착했습니다', cueKey: 'arrived');
    final result = await end(keepSpeech: true);
    _set(
      () => _status = [
        '목적지에 도착해 안내를 끝냈습니다',
        if (result == null) unsentNotice,
      ].join('. '),
    );
  }

  /// 위치가 끊긴 동안에도 시간표로 구간·남은 정거장을 따라간다(지하).
  void _onTick() {
    if (_closed || _ending) return;
    final at = _readClock();
    // 위치가 아예 끊긴 지하에서도 활동 판정이 흐르게 한다.
    _activity.settle(at);
    if (_stay.isOver(at)) endStay();
    _followNextRide(at);
    if (!staying &&
        tracker.tick(at, activity: _activity.resolveRidingActivity(at))) {
      _enterLeg(arrived: true);
    }
    if (tracker.current.transitLeg) {
      _remainingStopCount = _stops.countRemainingStops(null, null, 0, at);
    }
    _wait.tick(at, tracker.shift);
    _startReplan(_replanTrigger.checkStationEntry(at, paused: _replanPaused));
    unawaited(_refreshNextArrivals());
    _instruction = _buildInstruction();
    _announce();
    _notify();
  }

  bool get _replanPaused => _rerouting || _ending || staying;

  /// 계획에 없는 역이나 열차로 가는 것으로 판정되면 그에 맞게 다시 찾는다.
  void _replanOnUnplannedRail(LatLng here, double accuracyMeters, DateTime at) {
    final trigger = _replanTrigger;
    _startReplan(trigger.checkStationEntry(at, paused: _replanPaused));
    _startReplan(
      trigger.checkStationExit(here, accuracyMeters, at, paused: _replanPaused),
    );
    _startReplan(
      trigger.checkSurfaceTrain(
        here,
        accuracyMeters,
        at,
        paused: _replanPaused,
      ),
    );
  }

  /// 다시 찾을 것이 있으면 시작한다. 바로 _replanPaused 가 되어 같은 표본에서 둘을 시작하지 않는다.
  void _startReplan(Replan? replan) {
    if (replan != null) unawaited(_replan(replan));
  }

  /// 따릉이 구간에서 "다른 대여소에 반납" 을 누를 수 있다. 재탐색·체류·종료 중에는 못 누른다.
  bool get canReturnBike =>
      tracker.current.mode == 'BICYCLE' &&
      !_rerouting &&
      !_ending &&
      !_ended &&
      !staying;

  /// 사용자가 계획과 다른 대여소에 반납했다. 현재 위치에서 걸어가는 경로로 자전거 구간과 뒤 도보 구간을 갈아 끼운다.
  Future<void> returnBikeElsewhere() async {
    if (!canReturnBike) return;
    final here = _here;
    if (here == null) {
      _set(() => _status = '현재 위치를 아직 받지 못했습니다');
      return;
    }
    await _replan(_replanner.buildBikeReturnReplan(here));
  }

  /// 지금 위치에서 목적지까지 다시 찾을 수 있다. 경유지가 있으면 지금이 어느 경유지 앞인지 알 수 없어 찾지 못한다.
  bool get canSearchAgain => request.via.isEmpty && !_replanPaused && !_ended;

  /// 사용자가 다시 찾기를 눌렀다. 지금 구간부터 현재 위치에서 목적지까지 새로 찾은 경로로 갈아 끼운다.
  Future<void> searchAgain() async {
    if (!canSearchAgain) return;
    final here = _here, hereAt = _hereAt, accuracyMeters = _accuracyMeters;
    if (here == null ||
        hereAt == null ||
        accuracyMeters == null ||
        _readClock().difference(hereAt) > _searchPositionMaxAge ||
        accuracyMeters > _searchAccuracyMaxMeters) {
      _set(
        () => _status = '지금 위치를 알 수 없어 다시 찾지 못했습니다 — 지하철이면 역에 섰을 때 다시 눌러 주세요',
      );
      return;
    }
    await _replan(_replanner.buildRequestedReplan(here));
  }

  /// 다시 찾아 구간에 갈아 끼우고 알린다. 쓸 결과가 없거나 실패하면 원래 경로로 이어 간다.
  Future<void> _replan(Replan replan) async {
    final leg = tracker.current;
    _set(() {
      _rerouting = true;
      _status = replan.searching;
    });
    try {
      final result = await api.plan(replan.plan);
      if (_closed || _ending) return;
      // 기다리는 동안 구간이 넘어갔으면(자동 인계·버튼) 이 결과는 남의 구간 것이다. 이탈 셈은 구간이 바뀔 때
      // 이미 지워졌다.
      if (!identical(leg, tracker.current)) {
        _set(() => _status = '그 사이 구간이 바뀌어 원래 경로로 안내합니다');
        return;
      }
      _applyReplan(replan, result);
    } catch (e) {
      if (_ending) return; // 종료 중의 상태 문구를 덮지 않는다
      _replanTrigger.restartWalkCount();
      _set(() => _status = '경로를 다시 찾지 못해 원래 경로로 안내합니다. ${describeFailure(e)}');
    } finally {
      _set(() => _rerouting = false);
    }
  }

  void _applyReplan(Replan replan, PlanResult result) {
    final notice = replan.apply(result);
    if (notice == null) {
      _replanTrigger.restartWalkCount();
      _set(() => _status = replan.notFound);
      return;
    }
    _replanTrigger.markReplanned(replan);
    unawaited(
      _voice.say(
        notice.utterance,
        cueKey: 'reroute:${_readClock().millisecondsSinceEpoch}',
      ),
    );
    _enterLeg(
      staysOnTrain: notice.staysOnTrain,
      ridesToStation: replan.approach.isNotEmpty,
    );
    _set(() => _status = notice.status);
  }

  /// 구간이 바뀌었을 때(자동·버튼 공통) 단계·정차 추적을 새 구간으로 갈아 끼우고 문구를 다시 만든다.
  void _enterLeg({
    /// 앞 구간을 마치고 넘어왔다. 그 끝이 체류하는 경유지면 체류를 시작한다. 이미 타고 가는 것으로 판정해
    /// 넘어왔으면(LegTracker.boardedByPosition) 경유지를 떠났으므로 넘기지 않는다.
    bool arrived = false,

    /// 사용자가 버튼으로 옮겼다.
    bool manual = false,

    /// 지금 탄 열차가 이 구간의 열차다.
    bool staysOnTrain = false,

    /// 다른 열차로 이 구간의 탑승역까지 가는 중이다(내릴 역을 지나쳐 다시 찾았을 때).
    bool ridesToStation = false,
  }) {
    final leg = tracker.current;
    _stay.enterLeg(arrived: arrived);
    _arrival.reset(); // 마지막 구간을 벗어났거나 갈아 끼웠으면 도착 셈을 다시 시작한다
    _steps = _createStepTracker(leg);
    _stops = StopTracker(leg, tracker.currentPoints, shift: tracker.shift);
    _remainingStopCount = leg.transitLeg ? leg.stops.length + 1 : 0;
    final here = _here, now = _readClock();
    _wait.enter(
      leg,
      riding: staysOnTrain || tracker.boardedByPosition,
      at: now,
      mayHaveBoarded: manual,
      shift: tracker.shift,
      mustArrive: ridesToStation,
    );
    // 손으로 옮긴 자리가 타는 곳 밖이면 타고 가는 중으로 시작하고, 타는 곳에서 잡히면 기다리는 중으로 바꾼다.
    if (manual && here != null && BoardingWait.isAway(leg, here, 0)) {
      _wait.update(here, 0, now);
    }
    _replanTrigger.startLeg(now, here: here, trustBoard: !manual);
    _forgetGroundAfterRail();
    unawaited(_refreshNextArrivals()); // 앞 구간의 다음 차를 지운 뒤에 문구를 만든다
    _instruction = _buildInstruction();
    unawaited(_refreshLandmarks());
    _announce();
    _persist(); // 구간·밀린 시간이 바뀔 때만 남기면 된다(_followNextRide 도 남긴다). 나머지는 안내 내내 그대로다
  }

  /// 지하철·철도 구간을 마치고 넘어왔으면 앞서 잰 지상 기준을 버린다. 같은 자리에서 구간만 갈아 끼웠으면 그대로 둔다.
  void _forgetGroundAfterRail() {
    final from = _legIndex, to = tracker.index;
    _legIndex = to;
    if (to <= from) return;
    final ridden = tracker.legs
        .sublist(from, to)
        .where((leg) => leg.ridesRail)
        .lastOrNull;
    if (ridden == null) return;
    _underground.forgetGround(
      alightedAt: LatLng(ridden.toLatitude, ridden.toLongitude),
    );
    _stationGround.forget();
  }

  /// 체류를 끝내고 경유지 다음 구간 안내로 돌아간다(체류 시각이 됐거나 사용자가 "지금 출발"을 눌렀을 때).
  void endStay() {
    if (!staying || _ending || _ended || _closed) return;
    _stay.end();
    _stops = StopTracker(
      tracker.current,
      tracker.currentPoints,
      shift: tracker.shift,
    );
    _wait.enter(
      tracker.current,
      riding: false,
      at: _readClock(),
      shift: tracker.shift,
    );
    unawaited(_refreshNextArrivals());
    _instruction = buildStayOverInstruction(_buildInstruction());
    _announce();
    _persist();
    _notify();
  }

  /// 진행 중인 안내를 디스크에 남긴다. 켜기 전이거나 끝나는 중이면 남길 것이 없다.
  void _persist() {
    if (_ticker == null || _ending || _closed) return;
    unawaited(
      store.save(
        GuideSnapshot(
          tripId: uploader.tripId,
          request: request,
          itinerary: itinerary,
          legs: tracker.legs,
          legIndex: tracker.index,
          shift: tracker.shift,
          startedAt: startedAt,
          stayUntil: stayUntil,
          arrival: _replanner.replannedEnd,
        ),
      ),
    );
  }

  /// 안내가 끝났다. 끝난 안내는 되살리지 않는다.
  Future<void> _handleFinished() async {
    await _stopTracking();
    if (_closed) {
      return; // 알림·미니 지도·저장소는 dispose 가 이미 치웠다. 그 뒤 걸린 새 안내의 것을 건드리지 않는다
    }
    await _statusNotification.cancel();
    _set(() => _ended = true);
    // 도착해 스스로 끝난 안내는 아무도 놓지 않는다. 도착 문장은 끝까지 읽고 음성 모델만 메모리에서 내린다.
    unawaited(_voice.close(keepSpeech: true));
    unawaited(GuideOverlayPlatform.stop());
    unawaited(store.clear());
  }

  /// 센서와 10초 점검을 끊는다. 화면이 닫힌 채 스스로 끝나면(목적지 도착) 아무도 dispose 를 부르지 않으므로 종료 경로가 여기서
  /// 끊는다.
  Future<void> _stopTracking() async {
    _ticker?.cancel();
    _ticker = null;
    await _sensors.cancel();
  }

  /// 사용자가 손으로 앞뒤 구간을 맞춘다.
  void goToPreviousLeg() {
    if (tracker.index == 0 || !canChangeLeg) return;
    tracker.goToPrevious(now: _readClock());
    _voice.forget('L${tracker.index}:');
    _enterLeg(manual: true);
    _notify();
  }

  void goToNextLeg() {
    if (tracker.isLast || !canChangeLeg) return;
    tracker.goToNext(now: _readClock());
    _voice.forget('L${tracker.index}:');
    _enterLeg(arrived: true, manual: true);
    _notify();
  }

  /// 지금 안내를 읽고(같은 안내 시점은 한 번만) 알림창 내용을 맞춘다.
  void _announce() {
    _voice.say(_instruction.utterance, cueKey: _instruction.cueKey);
    // 알림창은 접힌 상태에서 제목 한 줄만 보이므로 남은 시간을 제목 앞에 둔다.
    final at = arrival;
    final when = at == null ? '' : '도착 예정 ${formatClock(at.toLocal())} · ';
    _statusNotification.show(
      '남은 $remainMinutes분 · ${_instruction.now}',
      '$when다음: ${_instruction.next}',
    );
  }

  StepTracker _createStepTracker(Leg leg) => StepTracker(
    leg.steps,
    endLatitude: leg.toLatitude,
    endLongitude: leg.toLongitude,
  );

  Future<void> _refreshLandmarks([Future<void>? pending]) async {
    final before = _instruction;
    final hadLandmark = _landmarks
        .findNextTurnName(tracker.current, _steps.index)
        .isNotEmpty;
    await (pending ?? _landmarks.prefetch(tracker.current, _steps.index));
    if (_closed || _ending) return;
    final after = _buildInstruction();
    // 같은 회전인데 랜드마크 이름이 새로 붙었을 때만 다시 읽는다. 거리(now)는 걷기만 해도 바뀌므로 비교 기준이 못 된다.
    // 체류 중에는 체류 문구에 랜드마크가 들어가지 않으므로 다시 읽지 않는다.
    if (staying ||
        after.cueKey != before.cueKey ||
        hadLandmark ||
        _landmarks.findNextTurnName(tracker.current, _steps.index).isEmpty) {
      return;
    }
    _instruction = after;
    // 현재 회전 조회가 늦게 끝난 경우에만 보강 문장을 한 번 읽는다. 평소에는 앞선 단계에서 미리 받아 이 경로를 타지 않는다.
    await _voice.say(after.utterance, cueKey: '${after.cueKey}:landmark');
    _notify();
  }

  Instruction _buildInstruction() =>
      _stay.resolveInstruction(request, _buildLegInstruction());

  Instruction _buildLegInstruction() {
    final here = _here;
    final landmark = _landmarks.findNextTurnName(tracker.current, _steps.index);
    return buildInstruction(
      request: request,
      legIndex: tracker.index,
      legs: tracker.legs,
      stepIndex: _steps.index,
      stepRemainMeters: here == null || _steps.isEmpty
          ? null
          : _steps.measureRemainingMeters(here.latitude, here.longitude),
      stepPassedMeters: here == null || _steps.isEmpty
          ? 0
          : _steps.measurePassedMeters(here.latitude, here.longitude),
      remainingStopCount: _remainingStopCount,
      nextStopName: _stops.findNextStopName(),
      waitingToBoard: waitingToBoard,
      nextArrivals: nextArrivals,
      landmark: landmark,
    );
  }

  /// 지금 기다리는 대중교통 구간. 타러 걷는 중이면 타는 곳에 가까울 때(역 안 환승 통로면 늘) 그 구간이고, 아니면 null 이다.
  Leg? get _boardingLeg {
    final leg = tracker.current;
    if (waitingToBoard) return leg;
    if (leg.mode != 'WALK' || tracker.isLast) return null;
    final next = tracker.legs[tracker.index + 1];
    final here = _here;
    final isNear =
        leg.inStation ||
        (here != null &&
            measureDistanceMeters(
                  here.latitude,
                  here.longitude,
                  next.fromLatitude,
                  next.fromLongitude,
                ) <=
                _nearBoardingMeters);
    return next.transitLeg && isNear ? next : null;
  }

  Future<void> _refreshNextArrivals() async {
    if (!await _nextArrivals.refresh(_boardingLeg) || _closed || _ending) {
      return;
    }
    _followNextRide(_readClock());
    _instruction = _buildInstruction();
    _notify();
  }

  /// 밀린 시간(도착 예정과 시간표 판정)을 실시간으로 올 차에 맞춘다. 떠난 뒤에는 떠난 시각에 맞춘다.
  void _followNextRide(DateTime at) {
    if (staying) return;
    final rideAt = _wait.chooseRide(_nextArrivals.liveTimes, at);
    if (rideAt == null) return;
    final before = tracker.shift;
    tracker.expectDeparture(rideAt);
    if (tracker.shift == before) return;
    _stops.updateShift(tracker.shift);
    _persist();
  }

  void _observeGroundLevel(LatLng here, double accuracyMeters, DateTime at) {
    _underground.observePosition(here, accuracyMeters, at);
    _replanTrigger.observePosition(here, accuracyMeters, at);
    _buildingExit?.observePosition(here, accuracyMeters, _underground.level);
    unawaited(_refreshStationGround(here, accuracyMeters));
  }

  Future<void> _refreshStationGround(LatLng here, double accuracyMeters) async {
    if (!_underground.needsStationGround) return;
    await _stationGround.refresh(here, accuracyMeters);
    _underground.stationGroundHpa = _stationGround.hpa;
  }

  /// 안내를 끝낸다. 남은 샘플을 보내고 trip 을 닫아 서버가 이번 안내의 속도를 프로파일에 반영하게 한다.
  /// 종료 응답(요약용)을 돌려주고, 보내지 못했으면 폰에 남겨 두고(UnsentTraces) null 을 돌려준다. 여러 번 불러도 한 번만
  /// 끝낸다. keepSpeech 가 참이면 읽던 문장(도착 안내)을 끊지 않고 새 문장만 막는다.
  Future<Map<String, dynamic>?> end({bool keepSpeech = false}) =>
      _endResult ??= _end(keepSpeech: keepSpeech);

  Future<Map<String, dynamic>?> _end({required bool keepSpeech}) async {
    _ending = true;
    _set(() => _status = '이동 기록을 보내는 중…');
    await _voice.pause(keepSpeech: keepSpeech);
    // 위치 스트림은 다 보낸 뒤에 끊는다(_handleFinished). 위치 스트림이 포그라운드 서비스라 먼저 끊으면 백그라운드 앱은
    // 네트워크를 잃어 아래 요청이 나가지 못한다.
    final result = await uploader.finish();
    if (result == null) {
      await const UnsentTraces().save(api, uploader.tripId, uploader.pending);
    }
    await _handleFinished();
    return result;
  }

  void _set(void Function() change) {
    if (_closed) return;
    change();
    _notify();
  }

  void _notify() {
    if (!_closed) {
      notifyListeners();
      _updateOverlay();
    }
  }

  void _updateOverlay() {
    if (!_overlayEnabled || _closed || _ended) return;
    unawaited(
      GuideOverlayPlatform.update(
        GuideOverlaySnapshot.fromLeg(
          tracker.current,
          baseUrl: api.baseUrl,
          token: api.token,
          points: tracker.currentPoints,
          stepIndex: _steps.index,
          here: _here,
          instruction: _instruction,
          remainMinutes: remainMinutes,
          arrival: arrival,
        ),
      ),
    );
  }

  /// 안내를 놓는다(화면이 아니라 세션 자체를 버릴 때). end() 와 달리 서버의 trip 을 닫지 않는다.
  @override
  void dispose() {
    _closed = true;
    // 놓은 안내는 되살리지 않는다. 새 안내로 갈아타는 경우 ActiveGuide.set 이 이 dispose 를 먼저 부르고
    // 새 세션은 start() 뒤에 남기므로, 여기서 지워도 새 것을 지우지 않는다.
    unawaited(store.clear());
    unawaited(_sensors.cancel());
    uploader.dispose();
    _ticker?.cancel();
    unawaited(_voice.close());
    _statusNotification.cancel();
    GuideOverlayPlatform.stop();
    super.dispose();
  }
}
