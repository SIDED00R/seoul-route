/// 문장 하나를 읽는 함수. 실제 발화는 VoiceSpeaker 가, 테스트는 기록용 함수가 맡는다.
typedef Speak = Future<void> Function(String text);

/// 안내 문장을 소리로 읽는 것. stop 은 읽던 문장과 기다리던 문장을 버리고, close 는 멈춘 뒤 쓰던 메모리까지 놓는다.
/// close 의 keepSpeech 가 참이면 이미 맡긴 문장은 끝까지 읽는다.
abstract interface class VoiceSpeaker {
  Speak get speak;
  Future<void> stop();
  Future<void> close({bool keepSpeech = false});
}
