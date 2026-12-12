import 'package:flutter_test/flutter_test.dart';

import 'package:seoul_route/guide/boarding_detector.dart';

// 합성 좌표. 다음 지하철 구간 경로선은 위도 37.5 를 따라 동쪽으로 뻗고 탑승역은 경도 127.0 이다.
// 위도 37.5 에서 경도 0.001도 ≈ 88m.
const _lat = 37.5, _boardLon = 127.0;
const _mPerLon = 88220.0;

final _t0 = DateTime(2026, 11, 28, 12);

class _Feed {
  final detector = BoardingDetector();

  /// sec 초에 탑승역에서 경로선을 따라 alongM, 경로선 옆으로 lineM 떨어진 표본.
  bool at(int sec, double alongM, {double lineM = 0, double acc = 15}) =>
      detector.update(
        lat: _lat + lineM / 111195,
        lon: _boardLon + alongM / _mPerLon,
        accuracyM: acc,
        at: _t0.add(Duration(seconds: sec)),
        lineM: lineM,
        alongM: alongM,
      );
}

void main() {
  test('승강장에서 기다리다 탄 열차가 다음 역(탑승역에서 1.4km)에 닿으면 두 번째 표본에서 판정한다', () {
    final f = _Feed();
    for (var s = 0; s <= 120; s += 2) {
      expect(f.at(s, 30, lineM: 40), isFalse); // 승강장 — 탑승역을 지나지 않았다
    }
    expect(f.at(230, 1400, lineM: 20), isFalse);
    expect(f.at(232, 1400, lineM: 20), isTrue);
  });

  test('경로선 바로 위 길을 걸어 탑승역을 지나가도 판정하지 않는다', () {
    final f = _Feed();
    // 2초마다 2.8m(1.4m/s), 정확도 5m. 탑승역 앞 300m 에서 시작해 1.2km 까지.
    for (var i = 0; i * 2.8 < 900; i++) {
      expect(
        f.at(i * 2, 300 + i * 2.8, lineM: 10, acc: 5),
        isFalse,
        reason: '${300 + i * 2.8}m',
      );
    }
  });

  test('경로선에서 100m 넘게 떨어지면 열차 속도여도 판정하지 않는다', () {
    final f = _Feed();
    expect(f.at(0, 0), isFalse);
    expect(f.at(120, 1400, lineM: 150), isFalse);
    expect(f.at(122, 1400, lineM: 150), isFalse);
  });

  test('정확도 50m 넘는 표본은 셈에도 기준점에도 들지 않는다', () {
    final f = _Feed();
    expect(f.at(0, 0), isFalse);
    expect(f.at(100, 30, acc: 100), isFalse); // 기준점을 옮기지 않는다
    expect(f.at(120, 1400, acc: 80), isFalse);
    expect(f.at(122, 1400, acc: 80), isFalse);
    expect(f.at(124, 1400), isFalse);
    expect(f.at(126, 1400), isTrue);
  });

  test('첫 표본부터 탑승역을 지난 자리면 그 표본이 기준점이고, 그 뒤 열차 속도로 가면 판정한다', () {
    final f = _Feed();
    expect(f.at(0, 1400), isFalse);
    expect(f.at(30, 1400), isFalse); // 다음 역 정차
    expect(f.at(120, 2600), isFalse);
    expect(f.at(122, 2600), isTrue);
  });

  test('지우면 셈과 기준점이 사라지고 다음 표본이 기준점이 된다', () {
    final f = _Feed();
    expect(f.at(0, 0), isFalse);
    expect(f.at(120, 1400), isFalse);
    f.detector.reset();
    expect(f.at(122, 1400), isFalse);
    expect(f.at(124, 1400), isFalse);
  });
}
