import 'package:flutter_test/flutter_test.dart';
import 'package:seoul_route/guide/trace/trace_sample.dart';

void main() {
  test('TraceSample toJson with activity fields writes the server keys', () {
    final sample = TraceSample(
      timestamp: DateTime.utc(2026, 9, 15),
      latitude: 37.5,
      longitude: 127.0,
      accuracyMeters: 5,
      mode: 'walk',
      activity: 'vehicle',
      activityRaw: 'IN_VEHICLE',
      activityConfidence: 'HIGH',
    );
    expect(sample.toJson(), {
      'timestamp': '2026-09-15T00:00:00.000Z',
      'latitude': 37.5,
      'longitude': 127.0,
      'accuracy_meters': 5.0,
      'mode': 'walk',
      'activity': 'vehicle',
      'activity_raw': 'IN_VEHICLE',
      'activity_confidence': 'HIGH',
    });
  });
}
