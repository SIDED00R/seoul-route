import 'package:flutter_test/flutter_test.dart';

import '../support/guide_harness.dart';
import '../support/guide_lifecycle_fixture.dart';

void main() {
  useGuideFixture();

  // 세션이 정확도를 넘기지 않으면 지하에서 튄 위치가 도보 안내 단계를 넘긴다.
  test('GuideSession on a walk leg with a 100 m accuracy sample at the next '
      'corner does not advance the walk step', () async {
    final session = await startSession([
      {
        ...makeLegJson(to: '도착지', toLatitude: 37.5215),
        'from_latitude': 37.52,
        'steps': [
          {
            'direction': 'DEPART',
            'distance_meters': 100,
            'latitude': 37.52,
            'longitude': 127.0,
          },
          {
            'direction': 'LEFT',
            'distance_meters': 60,
            'latitude': 37.5209,
            'longitude': 127.0,
          },
          {
            'direction': 'RIGHT',
            'distance_meters': 60,
            'latitude': 37.5209,
            'longitude': 127.0007,
          },
        ],
      },
    ]);
    // 첫 모퉁이(LEFT) 위
    await push(makePosition(37.5209, 127.0, accuracyMeters: 100));

    expect(session.instruction.cueKey, 'L0:T1');
  });
}
