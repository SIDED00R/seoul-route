import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;

import 'api_client.dart';
import 'build_environment.dart';

/// 서버가 401 을 줬을 때의 안내. prod 설정에는 토큰 입력 칸이 없어 Google 로그인을 다시 하게 한다.
const loginExpiredMessage = BuildEnvironment.isProduction
    ? '로그인이 만료됨 — 설정에서 Google 계정으로 다시 로그인하세요'
    : '토큰이 없거나 만료됨 — 설정에서 입력';

/// 서버 호출이 실패한 이유와 할 일을 사용자에게 알리는 문장. 예외 원문은 영어이고 서버 주소와 검색 좌표가 들어 있어
/// 화면과 로그에 쓰지 않는다.
String describeFailure(Object error) {
  if (kDebugMode) {
    final reason = error is http.ClientException ? error.message : error;
    debugPrint('request failed: $reason');
  }
  return switch (error) {
    ApiException(status: 401) => loginExpiredMessage,
    ApiException(:final message) when message.isNotEmpty => message,
    // 서버가 직접 답한 오류에는 이유가 있다. 이유가 없으면 서버 앞의 프록시가 답한 것이다.
    ApiException(status: 502 || 503 || 504) => '서버가 꺼져 있거나 다시 켜지는 중입니다.',
    ApiException(:final status) => '서버가 요청을 처리하지 못했습니다(HTTP $status).',
    TimeoutException() => '서버가 제때 답하지 않습니다. PC 서버가 켜져 있는지와 Tailscale을 확인하세요.',
    http.ClientException() => '서버에 연결하지 못했습니다. 인터넷과 Tailscale을 확인하세요.',
    _ => '예상하지 못한 오류가 났습니다.',
  };
}
