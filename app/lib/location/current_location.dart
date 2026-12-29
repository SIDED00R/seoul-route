import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:geolocator/geolocator.dart';

import '../api_client.dart';
import '../place/place.dart';

/// 오차가 이보다 크면 가까운 건물 이름이 엉뚱할 수 있어 이름 대신 오차를 보인다.
const _nameableAccuracyMeters = 100;

/// 현재 위치를 못 받은 이유(화면에 그대로 보여 준다).
class LocationException implements Exception {
  const LocationException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// 현재 위치를 못 받았을 때 화면에 보일 문장.
String describeLocationFailure(Object error) {
  if (error is LocationException) return error.message;
  if (kDebugMode) debugPrint('current location failed: $error');
  return '현재 위치를 받지 못했습니다. 잠시 뒤 다시 누르세요.';
}

/// 폰의 현재 위치를 출발지로 쓸 Place 로 만든다. ask 가 false 면 권한이 없을 때 묻지 않고 실패한다.
Future<Place> locateCurrentPlace(ApiClient api, {bool ask = true}) async {
  await _requireLocationAccess(ask: ask);
  try {
    final position = await Geolocator.getCurrentPosition(
      locationSettings: const LocationSettings(
        accuracy: LocationAccuracy.high,
        timeLimit: Duration(seconds: 15),
      ),
    );
    final description = await _describePosition(api, position);
    return Place(
      name: description.isEmpty ? '현재 위치' : '현재 위치 · $description',
      address: '',
      latitude: position.latitude,
      longitude: position.longitude,
    );
  } on TimeoutException {
    throw const LocationException('15초 안에 위치를 받지 못했습니다. 잠시 뒤 다시 누르세요.');
  }
}

/// "현재 위치" 뒤에 붙일 건물 이름이나 오차. 이름을 못 받으면 빈 문자열이다. 서버는 첫 낱말이 "…역" 인 출발지만 역에
/// 맞추므로, 건물 이름이 역이어도 "현재 위치" 뒤에 붙이면 받은 좌표에서 출발한다.
Future<String> _describePosition(ApiClient api, Position position) async {
  if (position.accuracy > _nameableAccuracyMeters) {
    return '오차 약 ${position.accuracy.round()}m';
  }
  try {
    final reversed = await api.reversePlace(
      position.latitude,
      position.longitude,
    );
    return reversed.name;
  } catch (e) {
    // 이름은 있으면 좋은 것이라 서버 미설정(503)·오류·시간 초과면 좌표만 쓴다. 예외 원문에는 좌표가 든 주소가 있다.
    if (kDebugMode) debugPrint('reverse place failed: ${e.runtimeType}');
    return '';
  }
}

/// 위치 서비스가 꺼져 있거나 권한이 없으면 LocationException 을 던진다. ask 가 false 면 권한을 묻지 않는다.
Future<void> _requireLocationAccess({required bool ask}) async {
  if (!await Geolocator.isLocationServiceEnabled()) {
    throw const LocationException('기기 위치 서비스가 꺼져 있습니다.');
  }
  var permission = await Geolocator.checkPermission();
  if (permission == LocationPermission.denied && ask) {
    permission = await Geolocator.requestPermission();
  }
  if (permission == LocationPermission.denied ||
      permission == LocationPermission.deniedForever) {
    throw const LocationException('위치 권한이 없습니다. 설정에서 허용한 뒤 다시 누르세요.');
  }
}

/// 권한을 묻지 않는 locateCurrentPlace. 사용자가 누르지 않았을 때 쓴다.
Future<Place> locateCurrentPlaceQuietly(ApiClient api) =>
    locateCurrentPlace(api, ask: false);
