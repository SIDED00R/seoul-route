import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/active_guide.dart';
import 'package:seoul_route/guide/guide_session.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

final _departure = DateTime.parse('2026-09-20T09:00:00+09:00');

/// 약 3.3km 를 네 정거장에 가는 지하철 구간. 정차는 2분 간격이다.
final _fourStops = {
  ...makeSubwayJson(37.53),
  'next_stop': '역1',
  'end': '2026-09-20T09:08:00+09:00',
  'stops': [
    _makeStop('역1', 37.508, 120),
    _makeStop('역2', 37.516, 240),
    _makeStop('역3', 37.524, 360),
  ],
};

Map<String, dynamic> _makeStop(
  String name,
  double latitude,
  int offsetSeconds,
) => {
  'name': name,
  'latitude': latitude,
  'longitude': 127.0,
  'offset_seconds': offsetSeconds,
};

void main() {
  useGuideFixture();

  // 정확도 70m 는 기다리는지 판정하기에는 충분하지만 경로선에 대어 정거장을 세기에는 부정확하다.
  test('GuideSession leaving the platform after waiting past the planned stops '
      'with imprecise positions counts every stop', () async {
    var clock = _departure;
    final session = await startSession([_fourStops], clock: () => clock);
    clock = _departure.add(const Duration(minutes: 5));
    await push(makePosition(37.5, 127.0, accuracyMeters: 70));
    expect(session.waitingToBoard, isTrue);

    clock = _departure.add(const Duration(minutes: 5, seconds: 30));
    await push(makePosition(37.504, 127.0, accuracyMeters: 70));
    expect(session.waitingToBoard, isFalse);
    expect(session.instruction.headline, contains('4정거장'));
  });

  // 승강장에서 위치가 끊긴 채 열차가 4분 늦는다. 시간표만 보면 그 전에 떠난 것으로 보고 다음 열차를 지운다.
  testWidgets('GuideSession without positions waits until the late live train '
      'comes', (tester) async {
    var clock = _departure;
    api.liveArrivals = [_departure.add(const Duration(minutes: 4))];
    final session = await startTicking(tester, [_fourStops], () => clock);
    clock = _departure.add(const Duration(minutes: 2));
    await tester.pump(GuideSession.tickInterval);
    expect(session.waitingToBoard, isTrue);
    expect(session.arrival, _departure.add(const Duration(minutes: 9)));

    clock = _departure.add(const Duration(minutes: 5));
    await tester.pump(GuideSession.tickInterval);
    expect(session.waitingToBoard, isFalse);
    expect(session.instruction.headline, contains('4정거장'));
    ActiveGuide.instance.clear();
  });
}
