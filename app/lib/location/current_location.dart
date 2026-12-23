import 'dart:async';

import 'package:geolocator/geolocator.dart';

import '../api_client.dart';
import '../place/place.dart';

/// 현재 위치를 못 받은 이유(화면에 그대로 보여 준다).
class LocationException implements Exception {
  const LocationException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// 폰의 현재 위치를 출발지로 쓸 Place 로 만든다. 이름은 "현재 위치 · <건물 이름>"(서버 역 앵커링은 첫 낱말이
/// "…역" 일 때만 걸리므로 건물 이름이 역이어도 좌표 출발이 유지된다), 주소 자리에는 좌표 대신 도로명 주소와
/// 정확도를 둔다(화면·스크린샷에 집 좌표를 드러내지 않는다). ask 가 false 면 권한이 없을 때 묻지 않고 실패한다.
Future<Place> locateCurrentPlace(ApiClient api, {bool ask = true}) async {
  await _requireLocationAccess(ask: ask);
  try {
    final position = await Geolocator.getCurrentPosition(
      locationSettings: const LocationSettings(
        accuracy: LocationAccuracy.high,
        timeLimit: Duration(seconds: 15),
      ),
    );
    final accuracy = '정확도 약 ${position.accuracy.round()}m';
    // 이름 조회는 있으면 좋은 것이다. 서버 미설정(503)·오류·시간 초과면 좌표만 쓴다.
    try {
      final reversed = await api.reversePlace(
        position.latitude,
        position.longitude,
      );
      if (reversed.name.isNotEmpty) {
        final address = reversed.address.isEmpty
            ? accuracy
            : '${reversed.address} · $accuracy';
        return Place(
          name: '현재 위치 · ${reversed.name}',
          address: address,
          latitude: position.latitude,
          longitude: position.longitude,
        );
      }
    } catch (_) {
      // 이름 없이 진행
    }
    return Place(
      name: '현재 위치',
      address: accuracy,
      latitude: position.latitude,
      longitude: position.longitude,
    );
  } on TimeoutException {
    throw const LocationException('15초 안에 위치를 받지 못했습니다. 잠시 뒤 다시 누르세요.');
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

/// 권한을 묻지 않는 locateCurrentPlace. 홈을 열 때와 경로 목록의 빈 출발지를 채울 때 쓴다.
Future<Place> locateCurrentPlaceQuietly(ApiClient api) =>
    locateCurrentPlace(api, ask: false);
