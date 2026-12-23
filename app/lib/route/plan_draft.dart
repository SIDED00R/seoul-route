import '../place/place.dart';
import 'plan_request.dart';
import 'plan_time.dart';

/// 고르는 중인 검색 조건. 출발·도착이 아직 비어 있을 수 있어 PlanRequest 와 나눈다.
class PlanDraft {
  PlanDraft({this.origin, this.destination});

  /// 지난 검색을 다시 할 때. 시각 조건은 옮기지 않고 지금 출발로 둔다.
  PlanDraft.fromRequest(PlanRequest request)
    : origin = request.origin,
      destination = request.destination {
    via.addAll(request.via);
    viaStayMinutes.addAll([
      for (var i = 0; i < request.via.length; i++) request.readStayMinutes(i),
    ]);
    if (request.segmentModes.isEmpty) {
      modes.addAll(List.filled(request.via.length, SegmentMode.any));
    } else {
      modes
        ..clear()
        ..addAll(request.segmentModes);
    }
  }

  static const _maxVia = 5; // 서버 검증과 같다

  Place? origin;
  Place? destination;
  final List<Place> via = [];
  final List<int> viaStayMinutes = []; // via 와 같은 길이
  final List<SegmentMode> modes = [SegmentMode.any]; // via 보다 하나 많다
  PlanTime _time = PlanTime.now;

  PlanTime get time => _time;

  set time(PlanTime value) {
    _time = value;
    _fitTime();
  }

  bool get canAddVia => via.length < _maxVia;

  /// 도착 시각은 경유지·구간 수단 고정이 없을 때만 서버가 받는다.
  bool get arriveAllowed =>
      via.isEmpty && modes.every((mode) => mode == SegmentMode.any);

  void addVia(Place place) {
    via.add(place);
    viaStayMinutes.add(0);
    modes.add(SegmentMode.any);
    _fitTime();
  }

  void removeVia(int i) {
    via.removeAt(i);
    viaStayMinutes.removeAt(i);
    modes.removeAt(i + 1);
  }

  void setModes(List<SegmentMode> values) {
    modes.setAll(0, values);
    _fitTime();
  }

  /// 출발·도착을 맞바꾼다. 경유지·체류·구간 수단은 순서를 뒤집는다.
  void swap() {
    final before = origin;
    origin = destination;
    destination = before;
    via.setAll(0, via.reversed.toList());
    viaStayMinutes.setAll(0, viaStayMinutes.reversed.toList());
    modes.setAll(0, modes.reversed.toList());
  }

  /// 도착 시각을 고를 수 없게 되면 같은 시각의 출발 시각으로 바꾼다.
  void _fitTime() {
    if (_time.kind == PlanTimeKind.arrive && !arriveAllowed) {
      _time = PlanTime(PlanTimeKind.depart, _time.at);
    }
  }

  /// 서버에 보낼 요청. 출발이나 도착이 비어 있으면 null.
  PlanRequest? buildRequest({required int bikeLimitMinutes}) {
    final from = origin;
    final to = destination;
    if (from == null || to == null) return null;
    return PlanRequest(
      origin: from,
      destination: to,
      via: List.of(via),
      segmentModes: List.of(modes),
      viaStayMinutes: List.of(viaStayMinutes),
      bikeLimitMinutes: bikeLimitMinutes,
      depart: _time.depart,
      arrive: _time.arrive,
    );
  }
}
