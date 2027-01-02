import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;
import 'package:latlong2/latlong.dart';

import 'auth/token_storage.dart';
import 'guide/deviation/nearby_station.dart';
import 'guide/instruction/next_arrival.dart';
import 'guide/trace/speed_profile.dart';
import 'guide/trace/trace_sample.dart';
import 'itinerary/itinerary.dart';
import 'place/favorite_place.dart';
import 'place/place.dart';
import 'plan/plan_request.dart';
import 'plan/recent_destination.dart';

class ApiException implements Exception {
  const ApiException(this.status, this.message);
  final int status;
  final String message;

  @override
  String toString() => 'HTTP $status: $message';
}

/// 서버 호출을 모은 곳. 카카오 REST API 키와 VWorld 키는 서버에만 있다.
class ApiClient {
  ApiClient({
    required this.baseUrl,
    required this._token,
    this.tokenStorage = const SecureTokenStorage(),
  }) {
    _usedTokens.add(_token);
  }

  /// 서버 주소. 예: http://10.0.2.2:8082 (에뮬레이터에서 개발 스택). 환경별 주소는 app/README.md 에 있다.
  final String baseUrl;

  /// 요청에 싣는 JWT. 서버가 응답 헤더로 연장한 토큰을 주면 그 토큰으로 바뀐다.
  String get token => _token;
  String _token;

  /// 토큰이 나타내는 서버 사용자 id(JWT 의 sub). 토큰이 바뀌어도 계정이 같으면 같다. JWT 가 아니면 null.
  String? get userId {
    final parts = _token.split('.');
    if (parts.length != 3) return null;
    try {
      final payload = base64Url.decode(base64Url.normalize(parts[1]));
      return (jsonDecode(utf8.decode(payload)) as Map<String, dynamic>)['sub']
          as String?;
    } on FormatException {
      return null;
    }
  }

  /// 서버가 응답 헤더로 준 새 토큰을 저장하는 곳. 다음 실행부터 그 토큰을 쓴다.
  final TokenStorage tokenStorage;

  // 이 객체가 쓴 토큰(처음 받은 것과 연장받은 것). 저장소가 이 중 하나를 들고 있을 때만 연장 토큰을 저장한다.
  final Set<String> _usedTokens = {};

  static const _planTimeout = Duration(seconds: 70); // 서버 상한 60초보다 길게

  Map<String, String> get _headers => {
    'Authorization': 'Bearer $token',
    'Content-Type': 'application/json',
  };

  String get tileUrlTemplate => '$baseUrl/tiles/{z}/{x}/{y}.png';

  // 타일 지도는 받은 헤더 맵을 들고 있다가 타일을 받을 때마다 읽는다.
  // 그래서 토큰이 연장되면 맵을 새로 만들지 않고 이 맵의 값을 바꾼다.
  late final Map<String, String> tileHeaders = {
    'Authorization': 'Bearer $_token',
  };

  Future<Map<String, dynamic>> fetchHealth() async {
    final response = await http
        .get(Uri.parse('$baseUrl/health'))
        .timeout(const Duration(seconds: 10));
    return _decode(response);
  }

  /// 서버가 앱에 알려주는 Google 웹 클라이언트 ID(무인증). 서버에 미설정이면 빈 문자열.
  Future<String> fetchGoogleClientId() async {
    final response = await http
        .get(Uri.parse('$baseUrl/auth/config'))
        .timeout(const Duration(seconds: 10));
    return ((await _decode(response))['google_client_id'] as String?) ?? '';
  }

  /// Google ID 토큰 → 서버 JWT(무인증).
  Future<String> loginGoogle(String idToken) async {
    final response = await http
        .post(
          Uri.parse('$baseUrl/auth/google'),
          headers: {'Content-Type': 'application/json'},
          body: jsonEncode({'id_token': idToken}),
        )
        .timeout(const Duration(seconds: 15));
    final json = await _decode(response);
    return json['token'] as String;
  }

  Future<Map<String, dynamic>> fetchMe() async {
    final response = await http
        .get(Uri.parse('$baseUrl/users/me'), headers: _headers)
        .timeout(const Duration(seconds: 10));
    return _decode(response);
  }

  /// 좌표를 건물·주소 이름으로 바꾼다(GET /places/reverse). 이름을 못 찾으면 빈 문자열이 온다.
  Future<({String name, String address})> reversePlace(
    double latitude,
    double longitude,
  ) async {
    final uri = Uri.parse('$baseUrl/places/reverse').replace(
      queryParameters: {'latitude': '$latitude', 'longitude': '$longitude'},
    );
    final response = await http
        .get(uri, headers: _headers)
        .timeout(const Duration(seconds: 10));
    final json = await _decode(response);
    return (
      name: (json['name'] as String?) ?? '',
      address: (json['address'] as String?) ?? '',
    );
  }

  /// 장소 검색(GET /places/search). near 를 주면 서버가 체인·업종 검색에서 가까운 곳을 먼저 두고 거리를 붙인다.
  /// 입력하는 동안 이어 부르므로 client 를 계속 써서 연결을 새로 맺지 않는다.
  Future<List<Place>> searchPlaces(
    http.Client client,
    String query, {
    ({double latitude, double longitude})? near,
  }) async {
    final uri = Uri.parse('$baseUrl/places/search').replace(
      queryParameters: {
        'query': query,
        if (near != null) 'latitude': '${near.latitude}',
        if (near != null) 'longitude': '${near.longitude}',
      },
    );
    final response = await client
        .get(uri, headers: _headers)
        .timeout(const Duration(seconds: 15));
    final json = await _decode(response);
    return ((json['places'] as List<dynamic>?) ?? const [])
        .map((place) => Place.fromJson(place as Map<String, dynamic>))
        .toList();
  }

  /// 좌표 가까이에서 길 안내에 쓸 가게나 건물의 이름. 없으면 null.
  Future<String?> fetchLandmark(double latitude, double longitude) async {
    final uri = Uri.parse('$baseUrl/places/landmark').replace(
      queryParameters: {'latitude': '$latitude', 'longitude': '$longitude'},
    );
    final json = await _decode(
      await http
          .get(uri, headers: _headers)
          .timeout(const Duration(seconds: 10)),
    );
    final landmark = json['landmark'] as Map<String, dynamic>?;
    return landmark == null ? null : landmark['name'] as String;
  }

  /// 대중교통 구간 leg 를 탈 수 있는 다음 열차나 버스(이른 순). ended 는 지금 운행하지 않는 버스라는 뜻이다. readClock 은 응답을
  /// 받은 시각을 잰다.
  Future<({List<NextArrival> arrivals, bool ended})> fetchNextArrivals(
    Leg leg,
    DateTime Function() readClock,
  ) async {
    final uri = leg.ridesRail
        ? Uri.parse('$baseUrl/subway/arrivals').replace(
            queryParameters: {
              'line': leg.route,
              'station': leg.fromName,
              'next': leg.nextStop,
              'to': leg.toName,
            },
          )
        : Uri.parse('$baseUrl/bus/arrivals').replace(
            queryParameters: {
              'route_id': leg.routeId,
              'stop_id': leg.fromStopId,
              'route': leg.route,
            },
          );
    final json = await _decode(
      await http
          .get(uri, headers: _headers)
          .timeout(const Duration(seconds: 10)),
    );
    final receivedAt = readClock();
    return (
      arrivals: [
        for (final arrival in json['arrivals'] as List<dynamic>)
          NextArrival.fromJson(arrival as Map<String, dynamic>, receivedAt),
      ],
      ended: (json['ended'] as bool?) ?? false,
    );
  }

  /// 좌표에서 가까운 지하철역 지상의 지금 기압(hPa). 근처에 높이를 아는 역이 없으면 null.
  Future<double?> fetchStationGroundPressure(
    double latitude,
    double longitude,
  ) async {
    final uri = Uri.parse('$baseUrl/subway/ground-pressure').replace(
      queryParameters: {'latitude': '$latitude', 'longitude': '$longitude'},
    );
    final json = await _decode(
      await http
          .get(uri, headers: _headers)
          .timeout(const Duration(seconds: 10)),
    );
    return (json['pressure_hpa'] as num?)?.toDouble();
  }

  /// 좌표에서 가까운 지하철역과 승강장 깊이. 300m 안에 역이 없으면 null.
  Future<NearbyStation?> fetchNearestStation(
    double latitude,
    double longitude,
  ) async {
    final uri = Uri.parse('$baseUrl/subway/nearest-station').replace(
      queryParameters: {'latitude': '$latitude', 'longitude': '$longitude'},
    );
    final json = await _decode(
      await http
          .get(uri, headers: _headers)
          .timeout(const Duration(seconds: 10)),
    );
    final station = json['station'];
    return station == null
        ? null
        : NearbyStation.fromJson(station as Map<String, dynamic>);
  }

  /// 지나온 자리가 모두 도시철도 지상 선로 위인지.
  Future<bool> isOnSurfaceTrack(List<LatLng> points) async {
    final json = await _decode(
      await http
          .post(
            Uri.parse('$baseUrl/subway/surface-track'),
            headers: _headers,
            body: jsonEncode({
              'points': [
                for (final point in points)
                  {'latitude': point.latitude, 'longitude': point.longitude},
              ],
            }),
          )
          .timeout(const Duration(seconds: 10)),
    );
    return json['on_track'] as bool;
  }

  Future<List<FavoritePlace>> fetchFavoritePlaces() async {
    final json = await _decode(
      await http
          .get(Uri.parse('$baseUrl/users/me/favorites'), headers: _headers)
          .timeout(const Duration(seconds: 10)),
    );
    return ((json['favorites'] as List<dynamic>?) ?? const [])
        .map(
          (favorite) =>
              FavoritePlace.fromJson(favorite as Map<String, dynamic>),
        )
        .toList();
  }

  Future<FavoritePlace> createFavoritePlace(FavoritePlace favorite) async {
    final response = await http
        .post(
          Uri.parse('$baseUrl/users/me/favorites'),
          headers: _headers,
          body: jsonEncode(favorite.toInputJson()),
        )
        .timeout(const Duration(seconds: 10));
    return FavoritePlace.fromJson(await _decode(response));
  }

  Future<FavoritePlace> updateFavoritePlace(FavoritePlace favorite) async {
    final response = await http
        .put(
          Uri.parse('$baseUrl/users/me/favorites/${favorite.id}'),
          headers: _headers,
          body: jsonEncode(favorite.toInputJson()),
        )
        .timeout(const Duration(seconds: 10));
    return FavoritePlace.fromJson(await _decode(response));
  }

  Future<void> deleteFavoritePlace(String id) async {
    final response = await http
        .delete(Uri.parse('$baseUrl/users/me/favorites/$id'), headers: _headers)
        .timeout(const Duration(seconds: 10));
    await _decode(response);
  }

  /// 안내 1회 = trip. 서버가 발급한 id 로만 샘플을 올릴 수 있다.
  Future<String> startTrip() async {
    final response = await http
        .post(Uri.parse('$baseUrl/trips'), headers: _headers)
        .timeout(const Duration(seconds: 10));
    return (await _decode(response))['trip_id'] as String;
  }

  Future<void> uploadTraces(String tripId, List<TraceSample> samples) async {
    final response = await http
        .post(
          Uri.parse('$baseUrl/trips/$tripId/traces'),
          headers: _headers,
          body: jsonEncode({
            'samples': samples.map((sample) => sample.toJson()).toList(),
          }),
        )
        .timeout(const Duration(seconds: 15));
    await _decode(response);
  }

  /// trip 종료. 응답의 trip(이번 안내의 수단별 속도·채택 여부)과 profile(갱신된 내 속도)을 그대로 돌려준다.
  Future<Map<String, dynamic>> endTrip(String tripId) async {
    final response = await http
        .post(Uri.parse('$baseUrl/trips/$tripId/end'), headers: _headers)
        .timeout(const Duration(seconds: 15));
    return _decode(response);
  }

  Future<Map<String, SpeedProfile>> fetchMySpeed() async {
    final response = await http
        .get(Uri.parse('$baseUrl/users/me/speed'), headers: _headers)
        .timeout(const Duration(seconds: 10));
    final json = await _decode(response);
    return {
      for (final mode in ['walk', 'bicycle'])
        if (json[mode] != null)
          mode: SpeedProfile.fromJson(json[mode] as Map<String, dynamic>),
    };
  }

  /// 열어 본 경로의 목적지를 최근 목적지로 남긴다(서버는 검색 조건을 통째로 받는다). 이미 있는 목적지면 맨 위로 올린다.
  Future<void> saveRecentDestination(PlanRequest request) async {
    final response = await http
        .post(
          Uri.parse('$baseUrl/routes/recent'),
          headers: _headers,
          body: jsonEncode(request.toRecentJson()),
        )
        .timeout(const Duration(seconds: 10));
    await _decode(response);
  }

  /// 최근 목적지 목록(새 것부터).
  Future<List<RecentDestination>> fetchRecentDestinations() async {
    final response = await http
        .get(Uri.parse('$baseUrl/routes/recent'), headers: _headers)
        .timeout(const Duration(seconds: 10));
    return (((await _decode(response))['routes'] as List<dynamic>?) ?? const [])
        .map(
          (route) => RecentDestination.fromJson(route as Map<String, dynamic>),
        )
        .toList();
  }

  Future<void> clearRecentDestinations() async {
    final response = await http
        .delete(Uri.parse('$baseUrl/routes/recent'), headers: _headers)
        .timeout(const Duration(seconds: 10));
    await _decode(response);
  }

  Future<PlanResult> plan(PlanRequest request) async {
    final response = await http
        .post(
          Uri.parse('$baseUrl/routes/plan'),
          headers: _headers,
          body: jsonEncode(request.toJson()),
        )
        .timeout(_planTimeout);
    return PlanResult.fromJson(await _decode(response));
  }

  /// 응답 본문을 읽는다. 서버가 만료가 다가온 토큰 대신 쓸 새 토큰을 헤더로 실어 보냈으면 먼저 이후 요청과 타일 헤더를
  /// 그 토큰으로 바꾸고, 저장소가 이 객체가 쓴 토큰을 들고 있으면 저장한다.
  Future<Map<String, dynamic>> _decode(http.Response response) async {
    // http 패키지는 응답 헤더 이름을 소문자로 준다. 서버는 Renewed-Token 으로 보낸다.
    final renewedToken = response.headers['renewed-token'];
    if (renewedToken != null) {
      _token = renewedToken;
      _usedTokens.add(renewedToken);
      tileHeaders['Authorization'] = 'Bearer $renewedToken';
      try {
        // 설정에서 다른 토큰을 저장했거나 지운 뒤에 옛 ApiClient(진행 중인 안내 등)가 받은 연장은 저장하지 않는다.
        if (_usedTokens.contains(await tokenStorage.read())) {
          await tokenStorage.write(renewedToken);
        }
      } on PlatformException {
        // 보안 저장소 오류가 서버가 이미 처리한 응답을 실패로 만들지 않게 한다. 저장소에는 연장 전 토큰이 남는다.
      }
    }
    if (response.statusCode >= 400) {
      throw ApiException(response.statusCode, _readErrorReason(response));
    }
    if (response.body.isEmpty) return {};
    return jsonDecode(utf8.decode(response.bodyBytes)) as Map<String, dynamic>;
  }

  /// 서버가 본문에 쓴 실패 이유. 본문이 비었거나 JSON 이 아니면(서버 앞 프록시의 답) 빈 문자열이다.
  static String _readErrorReason(http.Response response) {
    try {
      final body = jsonDecode(utf8.decode(response.bodyBytes));
      return body is Map ? body['error'] as String? ?? '' : '';
    } on FormatException {
      return '';
    }
  }
}
