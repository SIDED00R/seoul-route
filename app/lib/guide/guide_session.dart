import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_activity_recognition/flutter_activity_recognition.dart';
import 'package:geolocator/geolocator.dart';
import 'package:latlong2/latlong.dart';

import '../api_client.dart';
import '../place/place.dart';
import '../route/clock.dart';
import '../route/itinerary.dart';
import '../route/leg_detail.dart';
import '../route/plan_request.dart';
import '../settings/settings_store.dart';
import 'activity_classifier.dart';
import 'arrival_detector.dart';
import 'background_location.dart';
import 'bike_return.dart';
import 'geo.dart' as geo;
import 'guide_overlay.dart';
import 'guide_store.dart';
import 'instruction.dart';
import 'leg_tracker.dart';
import 'off_route.dart';
import 'status_notification.dart';
import 'step_tracker.dart';
import 'stop_tracker.dart';
import 'trace_sample.dart';
import 'trace_uploader.dart';
import 'transit_deviation.dart';
import 'tts_speaker.dart';
import 'via_stay_instruction.dart';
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
    tracker = LegTracker(itinerary.legs, now: _readClock());
    _initializeTrackers();
  }

  /// 디스크에 남겨 둔 안내를 이어받는다(앱이 죽었다 다시 켜진 경우). start() 는 trip 을 새로 내지 않고
  /// 저장된 trip 에 이어 올린다.
  GuideSession.resume(
    GuideSnapshot snap, {
    required this.api,
    this.speak,
    this.store = const GuideStore(),
  }) : request = snap.request,
       itinerary = snap.itinerary,
       _clock = null,
       _resumedTripId = snap.tripId,
       startedAt = snap.startedAt {
    tracker = LegTracker.resume(
      snap.legs,
      index: snap.legIndex,
      shift: snap.shift,
    );
    _stayUntil = snap.stayUntil;
    _replannedEnd = snap.arrival;
    _initializeTrackers();
  }

  void _initializeTrackers() {
    _steps = _createStepTracker(tracker.current);
    _stops = StopTracker(
      tracker.current,
      tracker.currentPoints,
      shift: tracker.shift,
    );
    _remainingStops = tracker.current.transitLeg
        ? tracker.current.stops.length + 1
        : 0;
    _startTransitDeviation(trustBoard: false);
    _instr = _buildInstruction();
  }

  /// 위치 요청 간격 2초: 화면의 내 위치와 구간 넘김이 바로 따라오게. 서버로 올리는 표본은 TraceUploader 가
  /// minGap(5초)으로 솎는다 — 서버 speed 패키지의 표본 수 기준이 5초 간격을 전제한다.
  static const sampleInterval = Duration(seconds: 2);

  /// 위치가 아예 끊기는 지하에서도 시간표로 구간을 넘기려고 이 간격으로 한 번씩 본다.
  static const tickInterval = Duration(seconds: 10);

  /// 경로 이탈 재탐색을 이 간격보다 자주 하지 않는다.
  static const rerouteMinGap = Duration(minutes: 1);

  /// 도착 자동 종료가 실패하면 10초 점검마다 다시 보낸다. 도착 뒤 이 시간이 지나도 실패하면 위치 스트림을 끊고
  /// 사용자가 종료를 누르게 둔다.
  static const arrivalRetryFor = Duration(minutes: 5);

  final ApiClient api;
  final PlanRequest request;
  final Itinerary itinerary;

  /// 음성 안내 발화. 기본은 폰 내장 음성(TtsSpeaker)이고 테스트에서 바꿔 끼운다.
  final Speak? speak;

  /// 진행 중인 안내를 디스크에 남기는 곳. 앱이 죽어도 다시 켤 때 이어받는다.
  final GuideStore store;
  final DateTime Function()? _clock;

  /// 이어받은 안내의 서버 trip. null 이면 start() 가 새로 발급한다.
  final String? _resumedTripId;

  /// 안내를 시작한 시각. "현재 경로" 탭이 언제 시작했는지 보여 준다.
  final DateTime startedAt;

  /// 지금 어느 구간인가. 화면이 경로선·현재 구간을 그릴 때 읽는다.
  late final LegTracker tracker;

  late StepTracker _steps;
  late StopTracker _stops;
  late Instruction _instr;
  late int _remainingStops;
  final GuideStatusNotification _statusNotification = GuideStatusNotification();
  final ActivityClassifier _activity = ActivityClassifier();
  final OffRouteDetector _offRoute = OffRouteDetector();
  final BikeReturnDetector _bikeReturn = BikeReturnDetector();
  final TransitDeviationDetector _transitDeviation = TransitDeviationDetector();
  final ArrivalDetector _arrival = ArrivalDetector();

  /// 도착을 확정한 시각. 구간이 바뀌면 지운다. 값이 있는 동안 표본을 서버에 올리지 않고, 경로 이탈 재탐색을
  /// 시작하거나 적용하지 않으며, 10초 점검이 종료를 다시 보낸다.
  DateTime? _arrivedAt;

  /// 경유지 체류가 끝나는 시각(도착 + 체류). 체류 중이 아니면 null. 값이 있는 동안 구간 넘김·경로 이탈 재탐색·목적지
  /// 도착 판정을 하지 않고 체류 문구를 보여 준다. 시각이 되거나 endStay 를 부르면 다음 구간 안내로 돌아간다.
  DateTime? _stayUntil;
  final VoiceGuide _voice = VoiceGuide(enabled: false);
  late final DateTime? _plannedEnd = DateTime.tryParse(itinerary.end);

  /// 남은 여정을 통째로 다시 찾았으면 그 여정의 도착 시각(밀린 시간 더하기 전). 도착 예정은 _plannedEnd 대신 이 값을 기준으로 한다.
  DateTime? _replannedEnd;
  Timer? _ticker;
  TtsSpeaker? _speaker;
  TraceUploader? _uploader;
  StreamSubscription<Position>? _positions;
  StreamSubscription<Activity>? _activities;
  bool _activityOn = false;
  (String, String)? _rawActivity;
  LatLng? _here;
  double? _accuracyMeters;
  int _samples = 0;
  String _status = '준비 중…';
  bool _ending = false;
  bool _rerouting = false;
  DateTime? _lastReroute;
  bool _ended = false;
  bool _closed = false;
  bool _overlayEnabled = false;
  final Map<String, String?> _landmarks = {};
  final Set<String> _landmarksRequested = {};

  Instruction get instr => _instr;
  LatLng? get here => _here;
  double? get accuracyMeters => _accuracyMeters;
  int get samples => _samples;
  String get status => _status;
  bool get ending => _ending;

  /// 안내가 끝났거나 시작하지 못했다. "현재 경로" 탭은 이때 비운다.
  bool get ended => _ended;

  /// 경유지에서 머무는 중이다. 안내 화면은 이때 "지금 출발" 버튼을 보여 준다.
  bool get staying => _stayUntil != null;
  DateTime? get stayUntil => _stayUntil;
  bool get activityOn => _activityOn;
  String get activity => _activity.current;
  TraceUploader? get uploader => _uploader;

  /// 구간 수단과 감지된 활동이 다르다(그 동안의 샘플은 속도 학습에서 빠진다).
  bool get activityMismatch =>
      _activityOn &&
      ActivityClassifier.isMismatch(tracker.mode, _activity.current);

  /// 도착 예정 시각. 놓친 열차만큼 밀린 시간(LegTracker.shift)을 더한다.
  DateTime? get arrival => (_replannedEnd ?? _plannedEnd)?.add(tracker.shift);

  /// 남은 시간(분). 도착 예정 시각까지 남은 값이다.
  int get remainMinutes {
    final at = arrival;
    if (at == null) return 0;
    final left = at.difference(_readClock()).inSeconds;
    return left <= 0 ? 0 : (left / 60).round();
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

  /// 위치 권한·스트림·trip 발급·음성·활동 인식을 켠다. 실패하면 status 에 이유가 남고 세션은 끝난 상태(ended)가 된다.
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
          locationSettings: buildGuideLocationSettings(sampleInterval),
        ).listen(
          _onPosition,
          onError: (error) => _set(() => _status = '위치 오류: $error'),
        );
    if (!await _openTrip()) return;
    _persist();
    _set(() => _status = '안내 중');
    _ticker = Timer.periodic(tickInterval, (_) => _onTick());
    // 첫 발화부터 랜드마크를 쓰되 2초만 기다린다.
    // 늦게 도착한 결과는 진행 중인 안내에 비동기로 반영하고, 실패하면 거리 안내로 계속한다.
    final firstLandmarks = _prefetchLandmarks();
    try {
      await firstLandmarks.timeout(const Duration(seconds: 2));
    } on TimeoutException {
      unawaited(_refreshLandmarks(firstLandmarks));
    }
    if (_closed || _ended) return;
    // 되살린 안내의 체류가 이미 끝났으면 지난 체류 문구를 읽기 전에 끝낸다(음성은 아직 꺼져 있다).
    _checkStayOver(_readClock());
    _instr = _buildInstruction();
    await _startVoice();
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
      _startFailed('trip 발급 실패: $e');
      return false;
    }
  }

  /// 미니 지도 설정(켜짐·진하기)을 저장소에서 다시 읽어 이 안내에 바로 반영한다. 안내 시작 때와, 안내 중 설정 화면이
  /// 저장한 뒤에 부른다 — 설정값을 네이티브에 반영하는 곳은 여기뿐이라 켜기·끄기가 같은 경로로 반영된다
  /// (종료·폐기 때의 stop() 은 설정과 무관하게 끄는 별개 경로).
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

  /// 음성 안내 준비. 설정이 꺼져 있거나 폰에 쓸 수 있는 음성 엔진이 없으면 소리 없이 진행한다.
  Future<void> _startVoice() async {
    if (speak != null) {
      _voice.speak = speak;
      _voice.enabled = true;
    } else {
      if (!await SettingsStore.loadVoiceGuide()) return;
      _speaker = await TtsSpeaker.create();
      if (_closed || _ended) return;
      if (_speaker == null) {
        _set(() => _status = '안내 중 · 음성 엔진 없음');
        return;
      }
      _voice.speak = _speaker!.speak;
      _voice.enabled = true;
    }
    await _voice.say(_instr.utterance, cueKey: _instr.cueKey);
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
      // 판정이 바뀔 때만 오는 스트림. 확정·정지 감쇠는 settle 시점(위치 샘플과 10초 주기 점검)에 한다.
      _activities = recognition.activityStream.listen((activity) {
        if (_closed) return;
        _rawActivity = (activity.type.name, activity.confidence.name);
        _activity.observe(
          activity.type.name,
          activity.confidence.name,
          DateTime.now(),
        );
      }, onError: (_) {});
      _set(() => _activityOn = true);
    } catch (_) {
      // 플러그인·Play 서비스 없음 등: 활동 없이 진행
    }
  }

  void _onPosition(Position position) {
    if (_closed || _ending) return;
    final at = _readClock();
    _activity.settle(at);
    final here = LatLng(position.latitude, position.longitude);
    _checkStayOver(at);
    final refreshLandmarks = _advance(position, at);
    _remainingStops = tracker.current.transitLeg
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
    _samples++;
    _instr = _buildInstruction(here: here);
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
      _offRoute.reset();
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
      // 열차로 가는 중이면 걷는 사람 기준의 도보 이탈 재탐색보다 먼저 판정한다(시작한 재탐색이 도보 이탈을 막는다).
      _checkTransitDeviation(position, at);
      _checkOffRoute(position, at);
      _checkBikeReturned(position, at);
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
  /// 한 번만 참을 주므로 표본으로는 다시 부르지 않는다. 도착 뒤 arrivalRetryFor 가 지나도 실패하면 위치 스트림을 끊는다.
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
        _readClock().difference(arrivedAt) < arrivalRetryFor) {
      return;
    }
    await _stopTracking();
  }

  /// 위치가 끊긴 동안에도 시간표로 구간·남은 정거장을 따라간다(지하). 도착했는데 종료를 못 보냈으면 다시 보낸다.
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
      _remainingStops = _stops.countRemainingStops(null, null, 0, at);
    }
    _instr = _buildInstruction();
    _announce();
    _notify();
  }

  /// 도보 구간에서 경로를 벗어났으면 그 구간을 현재 위치에서 다시 찾는다. 대중교통은 정해진 노선을 따라가고
  /// 자전거는 양끝이 대여소로 묶여 있어(어디로 달리든 대여소에 반납한다) 둘 다 경로 이탈이 성립하지 않는다.
  /// 역 안 환승 통로도 보지 않는다 — 지하 위치는 정차 중에도 이탈 기준 60m 넘게 흔들린다(운영 궤적
  /// 실측). 거기서 다른 열차를 타거나 역 밖으로 나오는 것은 _checkTransitDeviation 이 맡는다.
  /// 대중교통 바로 뒤 도보 구간인데 아직 탈것 안(활동 인식 vehicle)이면 판정하지 않는다.
  void _checkOffRoute(Position position, DateTime at) {
    if (_rerouting ||
        _ending ||
        _arrivedAt != null ||
        _stayUntil != null ||
        tracker.current.mode != 'WALK' ||
        tracker.current.inStation) {
      return;
    }
    if (tracker.isRiding(_activity.resolveRidingActivity(at))) {
      _offRoute.reset();
      return;
    }
    final away = geo
        .projectOnPolyline(
          position.latitude,
          position.longitude,
          tracker.currentPoints,
        )
        .distanceMeters;
    if (!_offRoute.update(away, position.accuracy)) return;
    final last = _lastReroute;
    if (last != null && at.difference(last) < rerouteMinGap) {
      _offRoute.reset(); // 제한에 걸려 버린 신호라 다음 표본부터 다시 센다
      return;
    }
    _lastReroute = at;
    _replanLeg(LatLng(position.latitude, position.longitude));
  }

  /// 열차로 가는 동안 계획과 다르게 움직이면(다른 역에서 내려 걷거나, 다른 열차를 탔거나, 내릴 역을 지나쳤으면) 남은
  /// 여정을 지금 자리에서 다시 찾는다. 판정은 TransitDeviationDetector 로, 지하철·철도 구간과 역 안 환승 통로에서는 둘 다,
  /// 지하철·철도에서 내려서 걷는 구간에서는 다른 열차만 본다(정차 중 하차역 40m 안에 들어 구간이 먼저 넘어가도 열차에
  /// 남아 있을 수 있다). 지하철·철도를 타러 가는 도보 구간(LegTracker.walksToBoardRail)에서도 다른 열차만 본다(역 안·열차
  /// 안에서 안내를 시작하면 첫 구간이 역 밖으로 걷는 도보다). 경유지가 있는 안내는 지금이 어느 경유지 앞 구간인지 알 수
  /// 없어(체류 없는 경유지는 구간에 표시가 없다) 하지 않는다.
  void _checkTransitDeviation(Position position, DateTime at) {
    final leg = tracker.current;
    final i = tracker.index;
    final watchWalk = leg.ridesRail || leg.inStation;
    final afterRail =
        leg.mode == 'WALK' && i > 0 && tracker.legs[i - 1].ridesRail;
    final beforeRail = tracker.walksToBoardRail;
    if (_rerouting ||
        _ending ||
        _arrivedAt != null ||
        _stayUntil != null ||
        !(watchWalk || afterRail || beforeRail) ||
        request.via.isNotEmpty) {
      return;
    }
    final deviation = _observeTransit(position, at, leg, watchWalk);
    if (deviation == TransitDeviation.none) return;
    final last = _lastReroute;
    // 제한에 걸린 판정은 버린다(판정기는 이미 셈을 지웠다). 다음 표본부터 다시 센다.
    if (last != null && at.difference(last) < rerouteMinGap) return;
    _lastReroute = at;
    unawaited(
      _replanTrip(
        LatLng(position.latitude, position.longitude),
        onBoard: deviation == TransitDeviation.otherTrain,
      ),
    );
  }

  /// 위치 표본 하나를 열차 이탈 판정기에 넣는다. leg 는 지금 구간이다.
  TransitDeviation _observeTransit(
    Position position,
    DateTime at,
    Leg leg,
    bool watchWalk,
  ) {
    return _transitDeviation.update(
      latitude: position.latitude,
      longitude: position.longitude,
      accuracyMeters: position.accuracy,
      at: at,
      pathMeters: _measureRailPathMeters(position.latitude, position.longitude),
      boardMeters: geo.measureDistanceMeters(
        position.latitude,
        position.longitude,
        leg.fromLatitude,
        leg.fromLongitude,
      ),
      alightMeters: geo.measureDistanceMeters(
        position.latitude,
        position.longitude,
        leg.toLatitude,
        leg.toLongitude,
      ),
      riding: tracker.isRiding(_activity.resolveRidingActivity(at)),
      watchWalk: watchWalk,
    );
  }

  /// 계획 경로까지 거리 — 지금 구간과 여정의 모든 지하철·철도·역 안 구간 경로선 중 가장 가까운 것. 지난 구간을 넣어야
  /// 지난 역 자리가 다시 찍히는 튐을, 뒤 구간을 넣어야 구간이 늦게 따라온 표본을 계획 밖으로 보지 않는다.
  double _measureRailPathMeters(double latitude, double longitude) {
    var best = double.infinity;
    for (var k = 0; k < tracker.legs.length; k++) {
      final leg = tracker.legs[k];
      if (k != tracker.index && !leg.ridesRail && !leg.inStation) continue;
      final meters = geo
          .projectOnPolyline(latitude, longitude, tracker.points[k])
          .distanceMeters;
      if (meters < best) best = meters;
    }
    return best;
  }

  /// 구간에 들어올 때 열차 이탈 판정의 기준을 다시 잡는다. 위치·시간표로 넘어왔거나 다시 찾았으면(trustBoard) 이 구간
  /// 탑승역·지금이 기준점이다. 안내를 시작·이어받았거나 손으로 구간을 옮겼으면 마지막 위치가 탑승역 offLineMeters 안일 때만
  /// 그렇고, 아니면 첫 믿을 만한 표본이 기준점이다 — 역에서 먼 곳의 첫 표본들을 탑승역에서 열차 속도로 온 것으로 보지 않게.
  void _startTransitDeviation({bool trustBoard = true}) {
    final leg = tracker.current;
    final here = _here;
    final atBoard =
        trustBoard ||
        (here != null &&
            geo.measureDistanceMeters(
                  here.latitude,
                  here.longitude,
                  leg.fromLatitude,
                  leg.fromLongitude,
                ) <=
                TransitDeviationDetector.offLineMeters);
    _transitDeviation.start(
      at: _readClock(),
      boardLatitude: atBoard ? leg.fromLatitude : null,
      boardLongitude: atBoard ? leg.fromLongitude : null,
    );
  }

  /// 남은 여정을 지금 자리에서 목적지까지 다시 찾은 여정으로 갈아 끼운다. onBoard 면 서버가 가까운 역에서 열차를 타고
  /// 있는 것으로 찾고, 그 역에서 지하철·철도를 바로 타는 여정을 고른다(없으면 첫 여정). 서버 순서는 추천순이다.
  /// 내려서 걸으면(onBoard 아님) 지금 구간은 마친 것으로 남기고 그 뒤를, 열차로 가면 지금 구간부터 갈아 끼운다.
  Future<void> _replanTrip(LatLng from, {required bool onBoard}) => _replan(
    PlanRequest(
      origin: Place(
        name: '현재 위치',
        address: '',
        latitude: from.latitude,
        longitude: from.longitude,
      ),
      originOnBoard: onBoard,
      destination: request.destination,
      segmentModes: request.segmentModes,
      bikeLimitMinutes: request.bikeLimitMinutes,
    ),
    searching: onBoard ? '열차 안에서 다시 찾는 중…' : '지하철에서 내린 것 같아 다시 찾는 중…',
    found: onBoard ? '타고 있는 열차 기준으로 다시 찾았습니다' : '내린 곳에서 다시 찾았습니다',
    utterance: onBoard
        ? '계획과 다른 열차로 가고 있는 것 같아 경로를 다시 찾았습니다'
        : '지하철에서 내린 것 같아 지금 위치에서 경로를 다시 찾았습니다',
    apply: (result) => _applyReplannedTrip(result, onBoard: onBoard),
  );

  bool _applyReplannedTrip(PlanResult result, {required bool onBoard}) {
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
    final before = tracker.legs.length;
    tracker.replaceRest(
      _renameOriginToHere(chosen.legs),
      _readClock(),
      keepCurrent: !onBoard,
    );
    _replannedEnd = DateTime.tryParse(chosen.end);
    final after = tracker.legs.length;
    for (var k = tracker.index; k < (before > after ? before : after); k++) {
      _voice.forget('L$k:');
    }
    return true;
  }

  /// 현재 위치에서 이 구간의 도착지까지 도보로 다시 찾아 구간을 갈아 끼운다. 뒤 구간은 그대로 둔다 —
  /// 다시 찾은 결과로 뒤 탑승을 놓치는 경우는 보지 않는다.
  Future<void> _replanLeg(LatLng from) => _replanOnFoot(
    from,
    count: 1,
    searching: '경로를 벗어나 다시 찾는 중…',
    found: '경로를 다시 찾았습니다',
    utterance: '경로를 벗어나 다시 찾았습니다',
  );

  /// 따릉이 구간에서 계획과 다른 대여소에 반납하고 걷기 시작한 것으로 보이면 자전거 구간과 뒤 도보 구간을 걸어가는
  /// 경로로 갈아 끼운다. 판정은 BikeReturnDetector. 자동 판정 없이도 안내 화면의 "다른 대여소에 반납" 으로 바로 한다.
  void _checkBikeReturned(Position position, DateTime at) {
    if (_rerouting ||
        _ending ||
        _arrivedAt != null ||
        _stayUntil != null ||
        tracker.current.mode != 'BICYCLE') {
      _bikeReturn.reset();
      return;
    }
    final leg = tracker.current;
    if (!_bikeReturn.update(
      latitude: position.latitude,
      longitude: position.longitude,
      stationMeters: geo.measureDistanceMeters(
        position.latitude,
        position.longitude,
        leg.toLatitude,
        leg.toLongitude,
      ),
      routeMeters: geo
          .projectOnPolyline(
            position.latitude,
            position.longitude,
            tracker.currentPoints,
          )
          .distanceMeters,
      speedMetersPerSecond: position.speed,
      accuracyMeters: position.accuracy,
      at: at,
    )) {
      return;
    }
    unawaited(
      _replanFromBikeReturn(LatLng(position.latitude, position.longitude)),
    );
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
    await _replanFromBikeReturn(here);
  }

  /// 자전거 구간과 바로 뒤 도보 구간(있으면)을 현재 위치에서 그 도보 구간 끝(다음 탑승 정류장이나 목적지)까지 걷는 경로로
  /// 갈아 끼운다.
  Future<void> _replanFromBikeReturn(LatLng from) {
    final i = tracker.index;
    final count =
        i + 1 < tracker.legs.length && tracker.legs[i + 1].mode == 'WALK'
        ? 2
        : 1;
    return _replanOnFoot(
      from,
      count: count,
      searching: '반납한 곳에서 걸어가는 경로를 찾는 중…',
      found: '반납한 곳에서 걸어가는 경로로 안내합니다',
      utterance: '따릉이를 반납한 곳에서 걸어가는 경로로 다시 안내합니다',
    );
  }

  /// 현재 구간부터 count 개를 현재 위치에서 그 마지막 구간의 도착지까지 걷는 경로로 갈아 끼운다.
  Future<void> _replanOnFoot(
    LatLng from, {
    required int count,
    required String searching,
    required String found,
    required String utterance,
  }) {
    final target = tracker.legs[tracker.index + count - 1];
    return _replan(
      PlanRequest(
        origin: Place(
          name: '현재 위치',
          address: '',
          latitude: from.latitude,
          longitude: from.longitude,
        ),
        destination: Place(
          name: target.toName,
          address: '',
          latitude: target.toLatitude,
          longitude: target.toLongitude,
        ),
        segmentModes: const [SegmentMode.walk],
      ),
      searching: searching,
      found: found,
      utterance: utterance,
      apply: (result) => _applyWalkingReplan(result, target, count),
    );
  }

  bool _applyWalkingReplan(PlanResult result, Leg target, int count) {
    var fresh = result.itineraries.isEmpty
        ? const <Leg>[]
        : _renameOriginToHere(result.itineraries.first.legs);
    // 체류하는 경유지로 가던 구간이면 그 표식을 새 경로의 마지막 구간에 옮긴다(도보 재탐색 응답에는 없다).
    // raw 에도 넣어야 안내 저장본을 되살렸을 때 남는다.
    if (target.stayVia > 0 && fresh.isNotEmpty) {
      fresh = [
        ...fresh.take(fresh.length - 1),
        Leg.fromJson({
          ...fresh.last.raw,
          'stay_via': target.stayVia,
          'stay_seconds': target.staySeconds,
        }),
      ];
    }
    if (fresh.isEmpty) return false;
    tracker.replaceCurrent(fresh, _readClock(), count: count);
    _voice.forget('L${tracker.index}:');
    return true;
  }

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

  /// 다시 찾기 공통 흐름. plan 으로 다시 찾고 apply 가 결과를 구간에 갈아 끼우면(false 면 쓸 결과가 없다) 다시 찾았다고
  /// 알린다. 쓸 결과가 없거나 실패하면 원래 경로로 이어 간다.
  Future<void> _replan(
    PlanRequest plan, {
    required String searching,
    required String found,
    required String utterance,
    required bool Function(PlanResult result) apply,
  }) async {
    final leg = tracker.current;
    _set(() {
      _rerouting = true;
      _status = searching;
    });
    try {
      final result = await api.plan(plan);
      if (_closed || _ending || _arrivedAt != null) return;
      // 기다리는 동안 구간이 넘어갔으면(자동 인계·버튼) 이 결과는 남의 구간 것이다. 이탈 셈은 구간이 바뀔 때
      // 이미 지워졌다.
      if (!identical(leg, tracker.current)) {
        _set(() => _status = '안내 중');
        return;
      }
      if (!apply(result)) {
        _offRoute.reset();
        _set(() => _status = '다시 찾은 경로가 없습니다 — 원래 경로로 안내합니다');
        return;
      }
      _offRoute.reset();
      _bikeReturn.reset();
      await _voice.say(
        utterance,
        cueKey: 'reroute:${_readClock().millisecondsSinceEpoch}',
      );
      _enterLeg();
      _set(() => _status = found);
    } catch (e) {
      _offRoute.reset();
      if (_ending || _arrivedAt != null) {
        return; // 종료 중이거나 도착했으면 그 상태 문구를 덮지 않는다
      }
      _set(() => _status = '재탐색 실패: $e. 원래 경로로 안내합니다');
    } finally {
      _set(() => _rerouting = false);
    }
  }

  /// 구간이 바뀌었을 때(자동·버튼 공통) 단계·정차 추적을 새 구간으로 갈아 끼우고 문구를 다시 만든다.
  /// arrived 는 앞 구간을 마치고 넘어왔다는 뜻이다(자동 넘김·"다음 구간"). 그 앞 구간 끝이 체류하는 경유지면 체류를
  /// 시작한다. 뒤로 가거나 구간을 갈아 끼웠거나 이미 타고 가는 것으로 판정해 넘어왔으면(LegTracker.boardedByPosition —
  /// 경유지를 이미 떠났다) 체류를 하지 않는다. manual 은 사용자가 버튼으로 옮겼다는 뜻이다.
  void _enterLeg({bool arrived = false, bool manual = false}) {
    final leg = tracker.current;
    _stayUntil = arrived ? _beginStay() : null;
    _arrival.reset(); // 마지막 구간을 벗어났거나 갈아 끼웠으면 도착 셈을 다시 시작한다
    _bikeReturn.reset();
    _arrivedAt = null;
    _steps = _createStepTracker(leg);
    _stops = StopTracker(leg, tracker.currentPoints, shift: tracker.shift);
    _remainingStops = leg.transitLeg ? leg.stops.length + 1 : 0;
    _startTransitDeviation(trustBoard: !manual);
    _instr = _buildInstruction();
    unawaited(_refreshLandmarks());
    _announce();
    _persist(); // 구간·밀린 시간이 바뀔 때만 남기면 된다(나머지는 안내 내내 그대로다)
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
    _instr = buildStayOverInstruction(_buildInstruction());
    _announce();
    _persist();
    _notify();
  }

  /// 진행 중인 안내를 디스크에 남긴다. trip 발급 전이거나 끝나는 중이면 남길 것이 없다.
  void _persist() {
    final up = _uploader;
    if (up == null || _ending || _ended || _closed) return;
    unawaited(
      store.save(
        GuideSnapshot(
          tripId: up.tripId,
          request: request,
          itinerary: itinerary,
          legs: tracker.legs,
          legIndex: tracker.index,
          shift: tracker.shift,
          startedAt: startedAt,
          stayUntil: _stayUntil,
          arrival: _replannedEnd,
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
    unawaited(GuideOverlayPlatform.stop());
    unawaited(store.clear());
  }

  /// 위치 스트림(포그라운드 서비스)·10초 점검·활동 인식을 끊는다. 화면이 닫힌 채 스스로 끝나면(목적지 도착)
  /// 아무도 dispose 를 부르지 않으므로 종료 경로가 여기서 끊는다.
  Future<void> _stopTracking() async {
    _ticker?.cancel();
    _ticker = null;
    await _positions?.cancel();
    _positions = null;
    await _activities?.cancel();
    _activities = null;
  }

  /// 사용자가 손으로 앞뒤 구간을 맞춘다.
  void goToPreviousLeg() {
    if (tracker.index == 0 || _ending || _ended) return;
    tracker.goToPrevious(now: _readClock());
    _offRoute.reset();
    _voice.forget('L${tracker.index}:');
    _enterLeg(manual: true);
    _notify();
  }

  void goToNextLeg() {
    if (tracker.isLast || _ending || _ended) return;
    tracker.goToNext(now: _readClock());
    _offRoute.reset();
    _voice.forget('L${tracker.index}:');
    _enterLeg(arrived: true, manual: true);
    _notify();
  }

  /// 지금 안내를 읽고(같은 안내 시점은 한 번만) 알림창 내용을 맞춘다.
  void _announce() {
    _voice.say(_instr.utterance, cueKey: _instr.cueKey);
    // 알림창은 접힌 상태에서 제목 한 줄만 보이므로 남은 시간을 제목 앞에 둔다.
    final at = arrival;
    final when = at == null ? '' : '도착 예정 ${formatClock(at.toLocal())} · ';
    _statusNotification.show(
      '남은 $remainMinutes분 · ${_instr.now}',
      '$when다음: ${_instr.next}',
    );
  }

  StepTracker _createStepTracker(Leg leg) => StepTracker(
    leg.steps,
    endLatitude: leg.toLatitude,
    endLongitude: leg.toLongitude,
  );

  String _makeLandmarkKey(WalkStep step) =>
      '${step.latitude.toStringAsFixed(5)},${step.longitude.toStringAsFixed(5)}';

  Future<void> _prefetchLandmarks() async {
    final leg = tracker.current;
    if (leg.transitLeg || leg.steps.isEmpty) return;
    final targets = <WalkStep>[];
    var from = _steps.index;
    while (targets.length < 3) {
      final index = findNextTurnStepIndex(leg.steps, from);
      if (index < 0) break;
      targets.add(leg.steps[index]);
      from = index;
    }
    await Future.wait(
      targets.map((step) async {
        final key = _makeLandmarkKey(step);
        if (!_landmarksRequested.add(key)) return;
        for (var attempt = 0; attempt < 2; attempt++) {
          try {
            _landmarks[key] = (await api.fetchLandmark(
              step.latitude,
              step.longitude,
            ))?.name;
            return;
          } catch (_) {
            if (attempt == 0) continue;
            _landmarks.remove(key);
            _landmarksRequested.remove(key);
          }
        }
      }),
    );
  }

  Future<void> _refreshLandmarks([Future<void>? pending]) async {
    final before = _instr;
    final hadLandmark = _findCurrentTurnLandmark().isNotEmpty;
    await (pending ?? _prefetchLandmarks());
    if (_closed || _ending) return;
    final after = _buildInstruction();
    // 같은 회전인데 랜드마크 이름이 새로 붙었을 때만 다시 읽는다. 거리(now)는 걷기만 해도 바뀌므로 비교 기준이 못 된다.
    // 체류 중에는 체류 문구에 랜드마크가 들어가지 않으므로 다시 읽지 않는다.
    if (_stayUntil != null ||
        after.cueKey != before.cueKey ||
        hadLandmark ||
        _findCurrentTurnLandmark().isEmpty) {
      return;
    }
    _instr = after;
    // 현재 회전 조회가 늦게 끝난 경우에만 보강 문장을 한 번 읽는다. 평소에는 앞선 단계에서 미리 받아 이 경로를 타지 않는다.
    await _voice.say(after.utterance, cueKey: '${after.cueKey}:landmark');
    _notify();
  }

  /// 현재 구간의 다음 회전점에 붙은 랜드마크 이름. 없으면 빈 문자열.
  String _findCurrentTurnLandmark() {
    final leg = tracker.current;
    if (leg.transitLeg || leg.steps.isEmpty) return '';
    final turn = findNextTurnStepIndex(leg.steps, _steps.index);
    return turn >= 0 ? _landmarks[_makeLandmarkKey(leg.steps[turn])] ?? '' : '';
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
    final landmark = _findCurrentTurnLandmark();
    return buildInstruction(
      request: request,
      itinerary: itinerary,
      legIndex: tracker.index,
      legs: tracker.legs,
      stepIndex: _steps.index,
      stepRemainMeters: at == null || _steps.isEmpty
          ? null
          : _steps.measureRemainingMeters(at.latitude, at.longitude),
      remainingStops: _remainingStops,
      nextStopName: _stops.findNextStopName(),
      landmark: landmark,
    );
  }

  /// 안내를 끝낸다. 남은 샘플을 보내고 trip 을 닫아 서버가 이번 안내의 속도를 프로파일에 반영하게 한다.
  /// 성공하면 종료 응답(요약용), 보낼 샘플이 남았거나 실패하면 null 이고 status 에 이유가 남는다.
  /// keepSpeech 가 참이면 읽던 문장(도착 안내)을 끊지 않고 새 문장만 막는다.
  Future<Map<String, dynamic>?> end({bool keepSpeech = false}) async {
    if (_ending) return null;
    // 첫 await 전에 세운다 — 도착 재시도(_onTick)와 종료 버튼이 겹쳐도 한 번만 진행된다.
    _ending = true;
    _set(() => _status = '샘플 전송 중…');
    final up = _uploader;
    // 사용자가 누른 종료가 실패하면 안내가 이어지므로 음성을 끄기 전 상태로 되돌린다(_resumeAfterFailedEnd).
    final voiceWas = !keepSpeech && _voice.enabled;
    _voice.enabled = false;
    if (!keepSpeech) await _speaker?.stop();
    // 위치 스트림·10초 점검·알림은 _handleFinished 에서 끊는다(서버 종료가 성공한 뒤). 위치 스트림이 포그라운드 서비스라
    // 먼저 끊으면 백그라운드 앱은 네트워크를 잃어 아래 요청이 나가지 못한다.
    if (up == null) {
      await _handleFinished();
      return const {};
    }
    await up.flush();
    if (up.pending > 0) {
      _resumeAfterFailedEnd(voiceWas);
      _set(() {
        _ending = false;
        _status =
            '샘플 ${up.pending}개 전송 실패(${up.lastError}). 다시 종료를 누르면 재전송합니다.';
      });
      return null;
    }
    return _closeTrip(up, voiceWas);
  }

  /// 서버의 trip 을 닫는다. 성공하면 종료 응답, 실패하면 안내를 되살리고 null 을 돌려준다.
  Future<Map<String, dynamic>?> _closeTrip(
    TraceUploader up,
    bool voiceWas,
  ) async {
    try {
      final result = await api.endTrip(up.tripId);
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
    if (voiceWas) _voice.enabled = true;
    _uploader?.start();
  }

  void _endFailed(Object e) => _set(() {
    _ending = false;
    _status = '종료 실패: $e. 다시 종료를 누르세요.';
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
    final leg = tracker.current;
    LatLng? turn;
    if (!leg.transitLeg && leg.steps.isNotEmpty) {
      final index = findNextTurnStepIndex(leg.steps, _steps.index);
      if (index >= 0) {
        turn = LatLng(leg.steps[index].latitude, leg.steps[index].longitude);
      }
    }
    turn ??= LatLng(leg.toLatitude, leg.toLongitude);
    var color = int.tryParse(leg.color, radix: 16);
    color = color == null
        ? switch (leg.mode) {
            'WALK' => 0xFF616161,
            'BICYCLE' => 0xFF2E7D32,
            'BUS' => 0xFF1565C0,
            'SUBWAY' || 'RAIL' => 0xFFD84315,
            _ => 0xFF6A1B9A,
          }
        : 0xFF000000 | color;
    unawaited(
      GuideOverlayPlatform.update(
        GuideOverlaySnapshot(
          baseUrl: api.baseUrl,
          token: api.token,
          points: tracker.currentPoints,
          here: _here,
          turn: turn,
          now: _instr.now,
          next: _instr.next,
          remainMinutes: remainMinutes,
          arrival: arrival == null ? '' : formatClock(arrival!.toLocal()),
          color: color,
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
    _uploader?.dispose();
    _voice.enabled = false;
    _ticker?.cancel();
    _speaker?.stop();
    _statusNotification.cancel();
    GuideOverlayPlatform.stop();
    super.dispose();
  }
}
