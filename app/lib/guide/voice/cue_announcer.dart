import 'voice_catalog.dart';
import 'voice_speaker.dart';

/// 안내 문장을 읽되 같은 안내 시점(cueKey)은 한 번만 읽는다. 위치는 몇 초마다 들어오고 문장의 거리·정거장 수는 그때마다
/// 달라지므로, 문장이 아니라 시점 이름으로 되풀이를 막는다. 읽을 목소리를 열고 닫는 일도 한다.
class CueAnnouncer {
  CueAnnouncer({Speak? speak}) : _givenSpeak = speak;

  /// 목소리를 열지 않고 이것으로 읽는다. null 이면 openVoice 가 연 목소리로 읽는다.
  final Speak? _givenSpeak;
  VoiceSpeaker? _speaker;
  Future<void> _setup = Future.value(); // 진행 중인 목소리 준비
  bool _enabled = false;
  bool _wasEnabled = false; // pause 가 끄기 전에 읽고 있었다
  final Set<String> _spoken = {};

  /// 처음 읽을 준비를 한다. prepare 는 enable 이나 openVoice 를 부른다.
  Future<void> start(Future<void> Function() prepare) => _setup = prepare();

  /// 읽던 목소리를 닫고 다시 준비한다. 겹쳐 부르면 차례로 한다. 먼저 부른 쪽이 늦게 끝나 옛 목소리를 되살리지 않게 한다.
  Future<void> restart(Future<void> Function() prepare) =>
      _setup = _setup.then((_) async {
        await close();
        _speaker = null;
        await prepare();
      });

  void enable() => _enabled = true;

  /// voiceId 목소리를 열어 읽기 시작한다. 폰에 쓸 수 있는 음성 엔진이 없거나, 여는 동안 안내가 끝나(isAbandoned) 도로
  /// 닫았으면 false.
  Future<bool> openVoice(
    String voiceId, {
    required bool Function() isAbandoned,
  }) async {
    final speaker = await createVoiceSpeaker(voiceId);
    if (isAbandoned()) {
      await speaker?.close();
      return false;
    }
    _speaker = speaker;
    if (speaker == null) return false;
    enable();
    return true;
  }

  /// 안내를 끝내는 동안 새 문장을 읽지 않는다. keepSpeech 가 참이면 읽던 문장은 끝까지 읽고, 종료가 실패해도 resume 이 다시
  /// 켜지 않는다.
  Future<void> pause({required bool keepSpeech}) async {
    _wasEnabled = !keepSpeech && _enabled;
    _enabled = false;
    if (!keepSpeech) await _speaker?.stop();
  }

  /// 종료가 실패해 안내가 이어진다. pause 전에 읽고 있었으면 다시 읽는다. 그동안 목소리를 닫아 읽을 것이 없으면 false.
  bool resume() {
    if (!_wasEnabled) return true;
    if (_givenSpeak == null && _speaker == null) return false;
    enable();
    return true;
  }

  Future<void> close({bool keepSpeech = false}) async {
    _enabled = false;
    await _speaker?.close(keepSpeech: keepSpeech);
  }

  Future<void> say(String? text, {required String cueKey}) async {
    final speak = _givenSpeak ?? _speaker?.speak;
    if (!_enabled ||
        speak == null ||
        text == null ||
        text.isEmpty ||
        !_spoken.add(cueKey)) {
      return;
    }
    await speak(text);
  }

  /// prefix 로 시작하는 안내 시점을 다시 읽을 수 있게 한다. 구간을 손으로 옮기거나 갈아 끼웠을 때 부른다.
  void forget(String prefix) =>
      _spoken.removeWhere((key) => key.startsWith(prefix));
}
