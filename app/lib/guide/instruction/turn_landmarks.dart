import 'package:flutter/foundation.dart';

import '../../api_client.dart';
import '../../itinerary/itinerary.dart';
import '../../itinerary/leg_detail.dart';
import 'instruction.dart';

/// 도보·자전거 구간의 회전점마다 가까운 시설 이름을 서버에서 받아 두고, 다음 회전점의 이름을 찾아 준다.
class TurnLandmarks {
  TurnLandmarks(this._api);

  final ApiClient _api;
  final Map<String, String?> _landmarks = {};
  final Set<String> _landmarksRequested = {};

  /// stepIndex 뒤의 회전점 셋까지 이름을 받는다. 이미 요청한 곳은 다시 부르지 않고, 실패한 곳은 다음 호출 때
  /// 다시 부른다.
  Future<void> prefetch(Leg leg, int stepIndex) async {
    if (leg.transitLeg || leg.steps.isEmpty) return;
    final targets = <WalkStep>[];
    var from = stepIndex;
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
        for (var attempt = 1; attempt <= 2; attempt++) {
          try {
            _landmarks[key] = await _api.fetchLandmark(
              step.latitude,
              step.longitude,
            );
            return;
          } catch (e) {
            // 예외 원문에는 좌표가 든 주소가 있다.
            if (kDebugMode) {
              debugPrint('landmark failed ($attempt/2): ${e.runtimeType}');
            }
            // 잘못된 요청과 만료된 로그인은 다시 불러도 같다.
            if (e is ApiException && e.status < 500 && e.status != 429) break;
          }
        }
        _landmarksRequested.remove(key);
      }),
    );
  }

  /// stepIndex 다음 회전점에 붙은 랜드마크 이름. 없으면 빈 문자열.
  String findNextTurnName(Leg leg, int stepIndex) {
    if (leg.transitLeg || leg.steps.isEmpty) return '';
    final turn = findNextTurnStepIndex(leg.steps, stepIndex);
    return turn >= 0 ? _landmarks[_makeLandmarkKey(leg.steps[turn])] ?? '' : '';
  }

  String _makeLandmarkKey(WalkStep step) =>
      '${step.latitude.toStringAsFixed(5)},${step.longitude.toStringAsFixed(5)}';
}
