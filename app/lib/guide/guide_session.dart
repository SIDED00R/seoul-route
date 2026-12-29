import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_activity_recognition/flutter_activity_recognition.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';
import 'package:sensors_plus/sensors_plus.dart';

import '../api_client.dart';
import '../failure_message.dart';
import '../route/clock.dart';
import '../route/itinerary.dart';
import '../route/plan_request.dart';
import '../settings/settings_store.dart';
import 'activity_classifier.dart';
import 'arrival_detector.dart';
import 'background_location.dart';
import 'building_exit_recorder.dart';
import 'geo.dart' as geo;
import 'guide_overlay.dart';
import 'guide_store.dart';
import 'guide_voice.dart';
import 'instruction.dart';
import 'leg_replanner.dart';
import 'leg_tracker.dart';
import 'next_train_board.dart';
import 'route_deviation.dart';
import 'station_entry.dart';
import 'station_ground_pressure.dart';
import 'status_notification.dart';
import 'step_tracker.dart';
import 'stop_tracker.dart';
import 'surface_train.dart';
import 'trace_sample.dart';
import 'trace_uploader.dart';
import 'train_wait.dart';
import 'turn_landmarks.dart';
import 'underground_detector.dart';
import 'vehicle_motion.dart';
import 'via_stay_instruction.dart';
import 'voice_catalog.dart';
import 'voice_guide.dart';

/// 안내 한 번의 상태. 위치 스트림·구간 추적·음성·알림창·궤적 업로드를 들고 있으며 화면과 떨어져 있다 —
/// 안내 화면을 닫아도 살아 있어 다른 경로를 찾아보는 동안에도 안내가 이어진다. 끝내는 것은 end() 뿐이다.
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
       _resumedTripId = null,
       startedAt = (clock ?? DateTime.now)() {
    // 첫 구간의 시각은 건물 밖에 나온 때라, 지금 나서면 밖에 나올 시각과 견줘 늦은 만큼을 잡는다.
    tracker = LegTracker(
      itinerary.legs,
      now: _readClock().add(Duration(seconds: request.originBuildingSeconds)),
    );
    _initializeTrackers();
  }

  /// 디스크에 남겨 둔 안내를 이어받는다(앱이 죽었다 다시 켜진 경우). start() 는 trip 을 새로 내지 않고
  /// 저장된 trip 에 이어 올린다.
  GuideSession.resume(
    GuideSnapshot snapshot, {
    required this.api,
    this.speak,
    this.store = const GuideStore(),
  }) : request = snapshot.request,
       itinerary = snapshot.itinerary,
       _clock = null,
       _resumedTripId = snapshot.tripId,
       startedAt = snapshot.startedAt {
    tracker = LegTracker.resume(
      snapshot.legs,
      index: snapshot.legIndex,
      shift: snapshot.shift,
    );
    _stayUntil = snapshot.stayUntil;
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
    _wait.enter(tracker.current, riding: false);
    _deviation.startLeg(_readClock(), here: null, trustBoard: false);
    _instruction = _buildInstruction();
  }

  /// 위치 요청 간격. 화면의 내 위치와 구간 넘김이 바로 따라오게 짧게 둔다. 서버로 올리는 표본은 TraceUploader 가
  /// minGap 으로 솎는다.
  static const _sampleInterval = Duration(seconds: 2);

  /// 위치가 아예 끊기는 지하에서도 시간표로 구간을 넘기려고 이 간격으로 한 번씩 본다.
  static const tickInterval = Duration(seconds: 10);

  /// 기압 센서를 읽는 간격. 계단으로 내려가는 것을 보는 데는 이만큼이면 되고, 더 짧으면 배터리만 쓴다.
  static const _pressureInterval = Duration(seconds: 1);

  static const _noVoiceStatus = '안내 중 · 음성 엔진 없음';
  static const _noPositionStatus = '위치를 받지 못하고 있습니다. 기기의 위치 설정을 확인하세요.';

  /// 도착 자동 종료를 다시 보내는 기한(_endOnArrival).
  static const _arrivalRetryFor = Duration(minutes: 5);

  /// 탈 역에서 이 안으로 걸어오면 다음 열차 도착 시각을 보여 준다.
  static const _nearStationMeters = 500.0;

  final ApiClient api;
  final PlanRequest request;
  final Itinerary itinerary;

  /// 음성 안내 발화. 기본은 설정에서 고른 목소리(createVoiceSpeaker)이고 테스트에서 바꿔 끼운다.
  final Speak? speak;

  /// 진행 중인 안내를 디스크에 남기는 곳. 앱이 죽어도 다시 켤 때 이어받는다.
  final GuideStore store;
  final DateTime Function()? _clock;

  /// 이어받은 안내의 서버 trip. null 이면 start() 가 새로 발급한다.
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
  final ActivityClassifier _activity = ActivityClassifier();
  final VehicleMotionDetector _motion = VehicleMotionDetector();
  final UndergroundDetector _underground = UndergroundDetector();
  late final StationGroundPressure _stationGround = StationGroundPressure(
    api,
    _readClock,
  );

  /// 경유지가 있는 안내는 지금이 어느 경유지 앞인지 알 수 없어 남은 여정을 다시 찾지 못하므로 보지 않는다.
  late final StationEntryDetector? _stationEntry = request.via.isEmpty
      ? StationEntryDetector(
          api,
          tracker,
          _underground,
          destination: LatLng(
            request.destination.latitude,
            request.destination.longitude,
          ),
        )
      : null;
  late final SurfaceTrainDetector? _surfaceTrain = request.via.isEmpty
      ? SurfaceTrainDetector(api, tracker)
      : null;

  /// 이어받은 안내는 건물을 나온 뒤일 수 있어 재지 않는다.
  late final BuildingExitRecorder? _buildingExit = _resumedTripId == null
      ? BuildingExitRecorder(
          api,
          request.origin,
          plannedStart: DateTime.tryParse(itinerary.start),
        )
      : null;
  final TrainWait _wait = TrainWait();
  late final NextTrainBoard _nextTrains = NextTrainBoard(api, _readClock);
  late final RouteDeviationDetector _deviation = RouteDeviationDetector(
    tracker,
    hasVia: request.via.isNotEmpty,
  );
  final ArrivalDetector _arrival = ArrivalDetector();

  /// 도착을 확정한 시각. 구간이 바뀌면 지운다. 값이 있는 동안 표본을 서버에 올리지 않고, 경로 이탈 재탐색을
  /// 시작하거나 적용하지 않는다.
  DateTime? _arrivedAt;

  /// 경유지 체류가 끝나는 시각(도착 + 체류). 체류 중이 아니면 null. 값이 있는 동안 구간 넘김·경로 이탈 재탐색·목적지
  /// 도착 판정을 하지 않고 체류 문구를 보여 준다. 시각이 되거나 endStay 를 부르면 다음 구간 안내로 돌아간다.
  DateTime? _stayUntil;
  final VoiceGuide _voice = VoiceGuide();
  late final LegReplanner _replanner = LegReplanner(
    request: request,
    tracker: tracker,
    voice: _voice,
    readClock: _readClock,
  );
  late final DateTime? _plannedEnd = DateTime.tryParse(itinerary.end);
  Timer? _ticker;
  VoiceSpeaker? _speaker;
  Future<void> _voiceSetup = Future.value(); // 진행 중인 음성 준비
  TraceUploader? _uploader;
  StreamSubscription<Position>? _positions;
  StreamSubscription<Activity>? _activities;
  StreamSubscription<BarometerEvent>? _pressures;
  bool _activityOn = false;
  (String, String)? _rawActivity;
  LatLng? _here;
  double? _accuracyMeters;
  int _sampleCount = 0;
  String _status = '준비 중…';
  bool _ending = false;
  bool _rerouting = false;
  bool _ended = false;
  bool _closed = false;
  bool _trackingStopped = false;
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

  /// 앞뒤 구간으로 옮길 수 있다. 종료 중이거나, 도착 뒤 종료가 거듭 실패해 위치를 끊은 뒤에는 옮겨도 안내가 이어지지 않는다.
  bool get canChangeLeg => !_ending && !_ended && !_trackingStopped;

  /// 경유지에서 머무는 중이다. 안내 화면은 이때 "지금 출발" 버튼을 보여 준다.
  bool get staying => _stayUntil != null;
  DateTime? get stayUntil => _stayUntil;
  bool get activityOn => _activityOn;

  /// 지하철·철도 구간에서 아직 열차를 기다리는 중이다.
  bool get waitingForTrain => _stayUntil == null && _wait.waiting;

  /// 기다리거나 곧 탈 열차의 도착 문구("다음 열차 3분 뒤 …"). 없으면 빈 문자열.
  String get nextTrains => _nextTrains.describe();
  String get activity => _activity.current;

  TraceUploader? get uploader => _uploader;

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

  /// 시작하지 못한 세션은 끝난 세션이다. 같은 여정으로 다시 시작하면 새 세션을 만든다. trip 발급을 기다리는 동안
  /// 위치 표본이 띄운 진행 알림도 지운다(놓은 세션이면 새 안내의 알림이라 건드리지 않는다).
  void _startFailed(String reason) {
    _set(() {
      _status = reason;
      _ended = true;
    });
    if (!_closed) unawaited(_statusNotification.cancel());
  }

  /// 위치 권한·스트림·trip 발급·기압 센서·음성·활동 인식을 켠다. 실패하면 status 에 이유가 남고 세션은 끝난 상태(ended)가 된다.
  Future<void> start() async {
    if (!await _ensureLocationReady()) return;
    // 거부해도 안내는 계속한다(알림창에 안내 알림만 안 뜬다).
    await requestNotificationPermission();
    if (_closed) return;
    // 위치 포그라운드 서비스는 앱이 백그라운드로 간 뒤에는 시작되지 않는다(Android 12+,
    // ForegroundServiceStartNotAllowedException). 스트림은 trip 발급을 기다리기 전에 연다.
    // 발급 전 샘플은 서버에 올리지 않는다.
    _positions =
        Geolocator.getPositionStream(
          locationSettings: buildGuideLocationSettings(_sampleInterval),
        ).listen(
          _onPosition,
          onError: (error) {
            if (kDebugMode) debugPrint('position stream failed: $error');
            _set(() => _status = _noPositionStatus);
          },
        );
    if (!await _openTrip()) return;
    _persist();
    // trip 발급을 기다리는 동안 위치 스트림이 실패했으면 그 이유를 남겨 둔다.
    if (_status != _noPositionStatus) _set(() => _status = '안내 중');
    _ticker = Timer.periodic(tickInterval, (_) => _onTick());
    _startPressure();
    // 첫 발화부터 랜드마크를 쓰되 2초만 기다린다.
    // 늦게 도착한 결과는 진행 중인 안내에 비동기로 반영하고, 실패하면 거리 안내로 계속한다.
    final firstLandmarks = _landmarks.prefetch(tracker.current, _steps.index);
    try {
      await firstLandmarks.timeout(const Duration(seconds: 2));
    } on TimeoutException {
      unawaited(_refreshLandmarks(firstLandmarks));
    }
    if (_closed || _ended) return;
    // 되살린 안내의 체류가 이미 끝났으면 지난 체류 문구를 읽기 전에 끝낸다(음성은 아직 꺼져 있다).
    _checkStayOver(_readClock());
    _instruction = _buildInstruction();
    await (_voiceSetup = _startVoice());
    await _startActivity();
    await refreshOverlaySetting();
  }

  /// 위치 권한이 있고 기기 위치 서비스가 켜져 있는지 본다. 아니면 status 에 이유를 남기고 false 를 돌려준다.
  Future<bool> _ensureLocationReady() async {
    var permission = await Geolocator.checkPermission();
    if (permission == LocationPermission.denied) {
      permission = await Geolocator.requestPermission();
    }
    if (_closed) return false;
    if (permission == LocationPermission.denied ||
        permission == LocationPermission.deniedForever) {
      _startFailed('위치 권한이 없어 안내를 시작할 수 없습니다. 설정에서 허용한 뒤 다시 시작하세요.');
      return false;
    }
    if (!await Geolocator.isLocationServiceEnabled()) {
      _startFailed('기기 위치 서비스가 꺼져 있습니다.');
      return false;
    }
    return true;
  }

  /// trip 을 발급받아(이어받은 trip 이 있으면 그것으로) 궤적 업로더를 켠다. 발급에 실패했거나 기다리는 동안 안내를
  /// 놓았으면 false 를 돌려준다.
  Future<bool> _openTrip() async {
    try {
      final tripId = _resumedTripId ?? await api.startTrip();
      if (_closed || _ending || _ended) {
        // trip 발급을 기다리는 동안 안내를 놓았거나 끝냈다면 서버에 열린 기록을 남기지 않는다(이어받은 trip 은 그대로 둔다).
        if (_resumedTripId == null) {
          try {
            await api.endTrip(tripId);
          } catch (_) {
            // 이미 놓은 안내라 정리는 최선 노력으로 끝낸다.
          }
        }
        return false;
      }
      _uploader = TraceUploader(api: api, tripId: tripId)..start();
      return true;
    } catch (e) {
      await _positions?.cancel();
      _positions = null;
      _startFailed('안내를 시작하지 못했습니다. ${describeFailure(e)}');
      return false;
    }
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
  Future<void> refreshVoiceSetting() =>
      // 겹쳐 부르면 차례로 한다. 먼저 부른 쪽이 늦게 끝나 옛 목소리를 되살리지 않게 한다.
      _voiceSetup = _voiceSetup.then((_) => _restartVoice());

  Future<void> _restartVoice() async {
    _voice.enabled = false;
    await _speaker?.close();
    _speaker = null;
    if (_closed || _ending || _ended) return;
    await _startVoice();
  }

  /// 음성 안내 준비. 설정이 꺼져 있거나 폰에 쓸 수 있는 음성 엔진이 없으면 소리 없이 진행한다.
  Future<void> _startVoice() async {
    if (speak != null) {
      _voice.speak = speak;
      _voice.enabled = true;
    } else {
      if (!await SettingsStore.loadVoiceGuide()) return;
      final speaker = await createVoiceSpeaker(
        await SettingsStore.loadVoiceId(),
      );
      if (_closed || _ended) {
        await speaker?.close();
        return;
      }
      _speaker = speaker;
      if (_speaker == null) {
        // 위치를 못 받는 이유가 남아 있으면 그것이 먼저다.
        if (_status != _noPositionStatus) _set(() => _status = _noVoiceStatus);
        return;
      }
      // 음성 엔진이 없던 안내에 읽을 목소리가 생겼다.
      if (_status == _noVoiceStatus) _set(() => _status = '안내 중');
      _voice.speak = _speaker!.speak;
      _voice.enabled = true;
    }
    // 준비하는 동안 종료를 눌렀다. 그 종료가 실패하면 다음 위치 표본부터 읽는다.
    if (_ending) return;
    await _voice.say(_instruction.utterance, cueKey: _instruction.cueKey);
  }

  /// 활동 인식은 있으면 좋은 것이라 권한이 없어도 안내는 계속한다(샘플의 activity 만 빠진다).
  Future<void> _startActivity() async {
    final recognition = FlutterActivityRecognition.instance;
    try {
      var permission = await recognition.checkPermission();
      if (permission == ActivityPermission.DENIED) {
        permission = await recognition.requestPermission();
      }
      if (_closed || _ended || permission != ActivityPermission.GRANTED) return;
      _activities = recognition.activityStream.listen(
        (activity) {
          if (_closed) return;
          _rawActivity = (activity.type.name, activity.confidence.name);
          _activity.observe(
            activity.type.name,
            activity.confidence.name,
            _readClock(),
          );
        },
        onError: (error) {
          if (kDebugMode) debugPrint('activity stream failed: $error');
        },
      );
      _set(() => _activityOn = true);
    } catch (e) {
      if (kDebugMode) debugPrint('activity recognition failed: $e');
      // 플러그인·Play 서비스 없음 등: 활동 없이 진행
    }
  }

  /// 기압 센서를 켠다. 센서가 없는 폰은 지상·지하 판정 없이 안내한다(샘플의 기압도 빠진다).
  void _startPressure() {
    _pressures = barometerEventStream(samplingPeriod: _pressureInterval).listen(
      (event) {
        final at = _readClock();
        _underground.observePressure(event.pressure, at);
        _stationEntry?.observePressure(event.pressure, at);
        _buildingExit?.observePressure(event.pressure, at);
      },
      onError: (error) {
        if (kDebugMode) debugPrint('pressure stream failed: $error');
      },
    );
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
    _checkStayOver(at);
    final refreshLandmarks = _advance(position, at);
    if (_wait.update(here, position.accuracy, at)) _stops.observeWaiting(at);
    _replanOnUnplannedRail(here, position.accuracy, at);
    _remainingStopCount = tracker.current.transitLeg
        ? _stops.countRemainingStops(
            position.latitude,
            position.longitude,
            position.accuracy,
            at,
          )
        : 0;
    if (_arrivedAt == null) _uploadSample(position);
    _here = here;
    _accuracyMeters = position.accuracy;
    _sampleCount++;
    unawaited(_refreshNextTrains());
    _instruction = _buildInstruction(here: here);
    _announce();
    _notify();
    if (refreshLandmarks) unawaited(_refreshLandmarks());
    _checkArrived(position);
  }

  /// 위치 표본으로 구간이나 도보 안내 단계를 넘기고 이탈을 판정한다. 도보 단계가 넘어가 랜드마크를 다시 받아야 하면 true.
  bool _advance(Position position, DateTime at) {
    var refreshLandmarks = false;
    // 경유지에서 머무는 동안은 둘러보는 위치로 구간을 넘기지 않는다.
    if (_stayUntil == null &&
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
      if (_stayUntil == null &&
          !tracker.isRiding(_activity.resolveRidingActivity(at)) &&
          _steps.update(
            position.latitude,
            position.longitude,
            accuracyMeters: position.accuracy,
          )) {
        refreshLandmarks = true;
      }
      _replanOnDeviation(position, at);
    }
    return refreshLandmarks;
  }

  void _uploadSample(Position position) {
    _uploader?.add(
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
        _stayUntil != null ||
        tracker.isRiding(_activity.resolveRidingActivity(_readClock()))) {
      return;
    }
    final leg = tracker.current;
    if (!_arrival.update(
      geo.measureDistanceMeters(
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

  /// 도착을 알리고 안내를 끝낸다. 실패하면 상태줄에 사유가 남고 10초 점검(_onTick)이 다시 부른다 — ArrivalDetector 는
  /// 한 번만 참을 주므로 표본으로는 다시 부르지 않는다. 도착 뒤 _arrivalRetryFor 가 지나도 실패하면 위치 스트림을 끊는다.
  Future<void> _endOnArrival() async {
    final arrivedAt = _arrivedAt ??= _readClock();
    await _voice.say('목적지에 도착했습니다', cueKey: 'arrived');
    if (await end(keepSpeech: true) != null) {
      _set(() => _status = '목적지에 도착해 안내를 끝냈습니다');
      return;
    }
    // 다른 종료가 진행 중이거나 아직 기한 안이면 위치 스트림을 그대로 둔다.
    if (_ending ||
        _closed ||
        _readClock().difference(arrivedAt) < _arrivalRetryFor) {
      return;
    }
    await _stopTracking();
    _notify(); // 구간 넘기기 버튼을 막는다
  }

  /// 위치가 끊긴 동안에도 시간표로 구간·남은 정거장을 따라간다(지하).
  void _onTick() {
    if (_closed || _ending) return;
    if (_arrivedAt != null) {
      unawaited(_endOnArrival());
      return;
    }
    final at = _readClock();
    // 위치가 아예 끊긴 지하에서도 활동 판정이 흐르게 한다.
    _activity.settle(at);
    _checkStayOver(at);
    if (_stayUntil == null &&
        tracker.tick(at, activity: _activity.resolveRidingActivity(at))) {
      _enterLeg(arrived: true);
    }
    if (tracker.current.transitLeg) {
      _remainingStopCount = _stops.countRemainingStops(null, null, 0, at);
    }
    _wait.tick(at, tracker.shift);
    _replanOnStationEntry(at);
    unawaited(_refreshNextTrains());
    _instruction = _buildInstruction();
    _announce();
    _notify();
  }

  /// 표본이 계획과 다르게 움직인 것으로 판정되면 그에 맞는 다시 찾기를 시작한다.
  void _replanOnDeviation(Position position, DateTime at) {
    final deviation = _deviation.update(
      position,
      at,
      paused: _replanPaused,
      riding:
          _wait.approaching ||
          (_surfaceTrain?.isRiding ?? false) ||
          tracker.isRiding(_activity.resolveRidingActivity(at)),
      below: _stationEntry?.mayBeInStation(at) ?? false,
    );
    final from = LatLng(position.latitude, position.longitude);
    switch (deviation) {
      case RouteDeviation.none:
        return;
      case RouteDeviation.offWalkRoute:
        unawaited(_replan(_replanner.buildLegReplan(from)));
      case RouteDeviation.walkedAway:
        unawaited(_replan(_replanner.buildAlightedReplan(from)));
      case RouteDeviation.otherTrain:
        unawaited(_replan(_replanner.buildOnBoardReplan(from)));
      case RouteDeviation.bikeReturned:
        unawaited(_replan(_replanner.buildBikeReturnReplan(from)));
    }
  }

  bool get _replanPaused =>
      _rerouting || _ending || _arrivedAt != null || _stayUntil != null;

  void _replanOnUnplannedRail(LatLng here, double accuracyMeters, DateTime at) {
    _replanOnStationEntry(at);
    _replanOnStationExit(here, accuracyMeters, at);
    _replanOnSurfaceTrain(here, accuracyMeters, at);
  }

  /// 계획에 없는 역에 열차를 타러 들어갔으면 그 역에서 타는 경로로 다시 찾는다.
  void _replanOnStationEntry(DateTime at) {
    if (_replanPaused) return;
    final station = _stationEntry?.findEntered(
      at,
      // 버스 구간에서는 이동 속도로 정한 탈것도 본다. 걷는 구간까지 보면 버스에서 내린 뒤 2분 동안 판정하지 못한다.
      riding:
          tracker.isRiding(_activity.resolveRidingActivity(at)) ||
          (tracker.current.transitLeg && _activity.current == 'vehicle'),
    );
    if (station == null) return;
    unawaited(_replan(_replanner.buildEnteredStationReplan(station)));
  }

  /// 그렇게 바꾼 뒤 타지 않고 지상으로 나왔으면 그 자리에서 다시 찾는다.
  void _replanOnStationExit(LatLng here, double accuracyMeters, DateTime at) {
    if (_replanPaused) return;
    final left = _stationEntry?.hasLeftUnboarded(
      _replanner.enteredBoarding,
      accuracyMeters,
      at,
      waiting: _wait.waiting,
    );
    if (left != true) return;
    unawaited(_replan(_replanner.buildLeftStationReplan(here)));
  }

  /// 계획에 없는 지상 열차를 타고 가면 그 열차에서 이어 가는 경로로 다시 찾는다.
  void _replanOnSurfaceTrain(LatLng here, double accuracyMeters, DateTime at) {
    final riding = _surfaceTrain?.update(
      here,
      accuracyMeters,
      at,
      paused: _replanPaused,
    );
    if (riding != true) return;
    unawaited(_replan(_replanner.buildOnBoardReplan(here)));
  }

  /// 따릉이 구간에서 "다른 대여소에 반납" 을 누를 수 있다. 재탐색·체류·종료 중에는 못 누른다.
  bool get canReturnBike =>
      tracker.current.mode == 'BICYCLE' &&
      !_rerouting &&
      !_ending &&
      !_ended &&
      _stayUntil == null;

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

  /// 다시 찾아 구간에 갈아 끼우고 알린다. 쓸 결과가 없거나 실패하면 원래 경로로 이어 간다.
  Future<void> _replan(Replan replan) async {
    final leg = tracker.current;
    _set(() {
      _rerouting = true;
      _status = replan.searching;
    });
    try {
      final result = await api.plan(replan.plan);
      if (_closed || _ending || _arrivedAt != null) {
        _deviation.restartWalkCount();
        return;
      }
      // 기다리는 동안 구간이 넘어갔으면(자동 인계·버튼) 이 결과는 남의 구간 것이다. 이탈 셈은 구간이 바뀔 때
      // 이미 지워졌다.
      if (!identical(leg, tracker.current)) {
        _set(() => _status = '안내 중');
        return;
      }
      _applyReplan(replan, result);
    } catch (e) {
      _deviation.restartWalkCount();
      if (_ending || _arrivedAt != null) {
        return; // 종료 중이거나 도착했으면 그 상태 문구를 덮지 않는다
      }
      _set(() => _status = '경로를 다시 찾지 못해 원래 경로로 안내합니다. ${describeFailure(e)}');
    } finally {
      _set(() => _rerouting = false);
    }
  }

  void _applyReplan(Replan replan, PlanResult result) {
    final notice = replan.apply(result);
    if (notice == null) {
      _deviation.restartWalkCount();
      _set(() => _status = replan.notFound);
      return;
    }
    _deviation.markReplanned(approach: replan.approach);
    if (replan.plan.originOnBoard) _surfaceTrain?.markReplanned();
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
  /// arrived 면 앞 구간을 마치고 넘어온 것이라 그 끝이 체류하는 경유지일 때 체류를 시작한다. 이미 타고 가는 것으로 판정해
  /// 넘어왔으면(LegTracker.boardedByPosition) 경유지를 떠났으므로 arrived 가 아니다. manual 은 사용자가 버튼으로 옮긴 것이다.
  /// staysOnTrain 은 지금 탄 열차가 이 구간의 열차라는 뜻이고, ridesToStation 은 다른 열차로 이 구간의 탑승역까지 가는 중이라는
  /// 뜻이다(내릴 역을 지나쳐 다시 찾았을 때).
  void _enterLeg({
    bool arrived = false,
    bool manual = false,
    bool staysOnTrain = false,
    bool ridesToStation = false,
  }) {
    final leg = tracker.current;
    _stayUntil = arrived ? _beginStay() : null;
    _arrival.reset(); // 마지막 구간을 벗어났거나 갈아 끼웠으면 도착 셈을 다시 시작한다
    // 도착 종료가 실패하면 음성이 꺼진 채 남는다. 앞 구간으로 되돌리면 다시 켜고, 또 도착했을 때 도착 문장을 읽게 한다.
    if (_arrivedAt != null) {
      unawaited(refreshVoiceSetting());
      _voice.forget('arrived');
    }
    _arrivedAt = null;
    _steps = _createStepTracker(leg);
    _stops = StopTracker(leg, tracker.currentPoints, shift: tracker.shift);
    _remainingStopCount = leg.transitLeg ? leg.stops.length + 1 : 0;
    final here = _here;
    _wait.enter(
      leg,
      // 손으로 옮긴 자리가 탑승역 밖이면 이미 타고 가는 중이다.
      riding:
          staysOnTrain ||
          tracker.boardedByPosition ||
          (manual && here != null && TrainWait.isAway(leg, here, 0)),
      mustArrive: ridesToStation,
    );
    _deviation.startLeg(_readClock(), here: here, trustBoard: !manual);
    _forgetGroundAfterRail();
    unawaited(_refreshNextTrains()); // 앞 구간의 다음 열차를 지운 뒤에 문구를 만든다
    _instruction = _buildInstruction();
    unawaited(_refreshLandmarks());
    _announce();
    _persist(); // 구간·밀린 시간이 바뀔 때만 남기면 된다(나머지는 안내 내내 그대로다)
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

  /// 방금 들어온 구간 앞이 체류하는 경유지면 체류가 끝날 시각(지금 + 체류)을 돌려주고, 뒤 구간 예상 시각을 그 시각
  /// 출발 기준으로 민다. 아니면 null.
  DateTime? _beginStay() {
    final i = tracker.index;
    if (i == 0) return null;
    final before = tracker.legs[i - 1];
    if (before.stayVia <= 0 || before.staySeconds <= 0) return null;
    final until = _readClock().add(
      Duration(seconds: before.staySeconds.round()),
    );
    _shiftFrom(until);
    return until;
  }

  /// 현재 구간을 time 에 출발한다고 보고 밀린 시간을 다시 잰다(계획보다 이르면 0).
  void _shiftFrom(DateTime time) {
    final start = DateTime.tryParse(tracker.current.start);
    if (start == null) return;
    final late = time.difference(start);
    tracker.shift = late.isNegative ? Duration.zero : late;
  }

  void _checkStayOver(DateTime at) {
    final until = _stayUntil;
    if (until != null && !at.isBefore(until)) endStay();
  }

  /// 체류를 끝내고 경유지 다음 구간 안내로 돌아간다(체류 시각이 됐거나 사용자가 "지금 출발"을 눌렀을 때).
  void endStay() {
    if (_stayUntil == null || _ending || _ended || _closed) return;
    _stayUntil = null;
    _shiftFrom(_readClock());
    _stops = StopTracker(
      tracker.current,
      tracker.currentPoints,
      shift: tracker.shift,
    );
    _instruction = buildStayOverInstruction(_buildInstruction());
    _announce();
    _persist();
    _notify();
  }

  /// 진행 중인 안내를 디스크에 남긴다. trip 발급 전이거나 끝나는 중이면 남길 것이 없다.
  void _persist() {
    final uploader = _uploader;
    if (uploader == null || _ending || _ended || _closed) return;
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
          stayUntil: _stayUntil,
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
    unawaited(_speaker?.close(keepSpeech: true));
    unawaited(GuideOverlayPlatform.stop());
    unawaited(store.clear());
  }

  /// 위치 스트림(포그라운드 서비스)·10초 점검·활동 인식·기압 센서를 끊는다. 화면이 닫힌 채 스스로 끝나면(목적지 도착)
  /// 아무도 dispose 를 부르지 않으므로 종료 경로가 여기서 끊는다.
  Future<void> _stopTracking() async {
    _trackingStopped = true;
    _ticker?.cancel();
    _ticker = null;
    await _positions?.cancel();
    _positions = null;
    await _activities?.cancel();
    _activities = null;
    await _pressures?.cancel();
    _pressures = null;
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
    if (_stayUntil != null ||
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

  Instruction _buildInstruction({LatLng? here}) {
    final next = _buildLegInstruction(here: here);
    final until = _stayUntil;
    if (until == null || tracker.index == 0) return next;
    final before = tracker.legs[tracker.index - 1];
    return buildStayInstruction(
      request: request,
      stayVia: before.stayVia,
      staySeconds: before.staySeconds,
      until: until,
      now: _readClock(),
      legIndex: tracker.index,
      after: next,
    );
  }

  Instruction _buildLegInstruction({LatLng? here}) {
    final at = here ?? _here;
    final landmark = _landmarks.findNextTurnName(tracker.current, _steps.index);
    return buildInstruction(
      request: request,
      legIndex: tracker.index,
      legs: tracker.legs,
      stepIndex: _steps.index,
      stepRemainMeters: at == null || _steps.isEmpty
          ? null
          : _steps.measureRemainingMeters(at.latitude, at.longitude),
      stepPassedMeters: at == null || _steps.isEmpty
          ? 0
          : _steps.measurePassedMeters(at.latitude, at.longitude),
      remainingStopCount: _remainingStopCount,
      nextStopName: _stops.findNextStopName(),
      waitingForTrain: waitingForTrain,
      nextTrains: nextTrains,
      landmark: landmark,
    );
  }

  /// 지금 기다리는 지하철·철도 구간. 타러 걷는 중이면 탑승역에 가까울 때(역 안 환승 통로면 늘) 그 구간이고, 아니면 null 이다.
  Leg? get _boardingLeg {
    final leg = tracker.current;
    if (waitingForTrain) return leg;
    if (leg.mode != 'WALK' || tracker.isLast) return null;
    final next = tracker.legs[tracker.index + 1];
    final here = _here;
    final isNear =
        leg.inStation ||
        (here != null &&
            geo.measureDistanceMeters(
                  here.latitude,
                  here.longitude,
                  next.fromLatitude,
                  next.fromLongitude,
                ) <=
                _nearStationMeters);
    return next.ridesRail && isNear ? next : null;
  }

  Future<void> _refreshNextTrains() async {
    if (!await _nextTrains.refresh(_boardingLeg) || _closed || _ending) return;
    _instruction = _buildInstruction();
    _notify();
  }

  void _observeGroundLevel(LatLng here, double accuracyMeters, DateTime at) {
    _underground.observePosition(here, accuracyMeters, at);
    _stationEntry?.observePosition(here, accuracyMeters, at);
    _buildingExit?.observePosition(here, accuracyMeters, _underground.level);
    unawaited(_refreshStationGround(here, accuracyMeters));
  }

  Future<void> _refreshStationGround(LatLng here, double accuracyMeters) async {
    if (!_underground.needsStationGround) return;
    await _stationGround.refresh(here, accuracyMeters);
    _underground.stationGroundHpa = _stationGround.hpa;
  }

  /// 안내를 끝낸다. 남은 샘플을 보내고 trip 을 닫아 서버가 이번 안내의 속도를 프로파일에 반영하게 한다.
  /// 성공하면 종료 응답(요약용), 보낼 샘플이 남았거나 실패하면 null 이고 status 에 이유가 남는다.
  /// keepSpeech 가 참이면 읽던 문장(도착 안내)을 끊지 않고 새 문장만 막는다.
  Future<Map<String, dynamic>?> end({bool keepSpeech = false}) async {
    if (_ending) return null;
    // 첫 await 전에 세운다 — 도착 재시도(_onTick)와 종료 버튼이 겹쳐도 한 번만 진행된다.
    _ending = true;
    _set(() => _status = '샘플 전송 중…');
    final uploader = _uploader;
    // 사용자가 누른 종료가 실패하면 안내가 이어지므로 음성을 끄기 전 상태로 되돌린다(_resumeAfterFailedEnd).
    final voiceWas = !keepSpeech && _voice.enabled;
    _voice.enabled = false;
    if (!keepSpeech) await _speaker?.stop();
    // 위치 스트림·10초 점검·알림은 _handleFinished 에서 끊는다(서버 종료가 성공한 뒤). 위치 스트림이 포그라운드 서비스라
    // 먼저 끊으면 백그라운드 앱은 네트워크를 잃어 아래 요청이 나가지 못한다.
    if (uploader == null) {
      await _handleFinished();
      return const {};
    }
    await uploader.flush();
    if (uploader.pendingCount > 0) {
      _resumeAfterFailedEnd(voiceWas);
      _set(() {
        _ending = false;
        _status =
            '이동 기록 ${uploader.pendingCount}개를 보내지 못했습니다. 종료를 다시 누르세요. ${uploader.lastError}';
      });
      return null;
    }
    return _closeTrip(uploader, voiceWas);
  }

  /// 서버의 trip 을 닫는다. 성공하면 종료 응답, 실패하면 안내를 되살리고 null 을 돌려준다.
  Future<Map<String, dynamic>?> _closeTrip(
    TraceUploader uploader,
    bool voiceWas,
  ) async {
    try {
      final result = await api.endTrip(uploader.tripId);
      await _handleFinished();
      return result;
    } on ApiException catch (e) {
      // 409 = 서버가 이미 이 trip 을 닫고 학습까지 반영한 상태(앞선 종료 요청의 응답만 잃은 경우). 완료로 본다.
      if (e.status == 409) {
        _set(() => _status = '이미 종료된 안내입니다.');
        await _handleFinished();
        return const {};
      }
      _resumeAfterFailedEnd(voiceWas);
      _endFailed(e);
      return null;
    } catch (e) {
      _resumeAfterFailedEnd(voiceWas);
      _endFailed(e);
      return null;
    }
  }

  /// 종료가 실패해 안내가 이어질 때 end() 가 끈 음성과 주기 업로드를 다시 켠다.
  void _resumeAfterFailedEnd(bool voiceWas) {
    if (_closed) return;
    if (voiceWas && speak == null && _speaker == null) {
      // 종료를 기다리는 동안 목소리 설정이 바뀌어 읽던 목소리를 닫았다. 부른 쪽이 _ending 을 내린 뒤에 다시 준비한다.
      unawaited(refreshVoiceSetting());
    } else if (voiceWas) {
      _voice.enabled = true;
    }
    _uploader?.start();
  }

  void _endFailed(Object error) => _set(() {
    _ending = false;
    _status = '안내를 끝내지 못했습니다. 종료를 다시 누르세요. ${describeFailure(error)}';
  });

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
    _positions?.cancel();
    _activities?.cancel();
    _pressures?.cancel();
    _uploader?.dispose();
    _voice.enabled = false;
    _ticker?.cancel();
    _speaker?.close();
    _statusNotification.cancel();
    GuideOverlayPlatform.stop();
    super.dispose();
  }
}
