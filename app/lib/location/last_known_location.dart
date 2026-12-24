import 'package:flutter/foundation.dart';
import 'package:geolocator/geolocator.dart';

/// 장소 검색이 가까운 곳·거리에 쓰는 사용자 위치. 권한이 이미 있을 때만 읽고 새로 묻지 않는다.
/// 기기에 남은 마지막 위치가 없으면 새로 받되(10초 제한), 못 받거나 오류면 null.
Future<({double latitude, double longitude})?> readLastKnownLocation() async {
  try {
    final permission = await Geolocator.checkPermission();
    if (permission == LocationPermission.denied ||
        permission == LocationPermission.deniedForever) {
      return null;
    }
    final position =
        await Geolocator.getLastKnownPosition() ??
        await Geolocator.getCurrentPosition(
          locationSettings: const LocationSettings(
            accuracy: LocationAccuracy.medium,
            timeLimit: Duration(seconds: 10),
          ),
        );
    return (latitude: position.latitude, longitude: position.longitude);
  } catch (e) {
    if (kDebugMode) debugPrint('last known location failed: $e');
    return null;
  }
}
