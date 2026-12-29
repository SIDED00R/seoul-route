import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:latlong2/latlong.dart';
import 'package:seoul_route/api_client.dart';
import 'package:seoul_route/guide/sensing/station_ground_pressure.dart';

/// 응답을 붙잡아 두는 서버.
class _HeldApi extends ApiClient {
  _HeldApi() : super(baseUrl: 'http://x', token: 't');

  final reply = Completer<double?>();

  @override
  Future<double?> fetchStationGroundPressure(
    double latitude,
    double longitude,
  ) => reply.future;
}

void main() {
  test('StationGroundPressure forget while waiting drops the late '
      'answer', () async {
    final api = _HeldApi();
    final pressure = StationGroundPressure(api, DateTime.now);
    final refreshed = pressure.refresh(const LatLng(37.5, 127), 20);
    pressure.forget();
    api.reply.complete(1020);
    await refreshed;

    expect(pressure.hpa, isNull);
  });
}
