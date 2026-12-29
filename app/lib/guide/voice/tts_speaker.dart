import 'package:flutter/foundation.dart';
import 'package:flutter_tts/flutter_tts.dart';

import 'audio_focus.dart';
import 'guide_voice.dart';
import 'voice_speaker.dart';

/// 폰 내장 음성 합성으로 안내를 읽는다. 엔진이 없거나 준비에 실패하면 null 을 돌려주고 안내는 소리 없이 진행한다.
/// 읽는 동안 다른 앱 소리를 줄이는 오디오 포커스는 SpeechFocus 가 남은 발화 수로 잡고 놓는다.
class TtsSpeaker implements VoiceSpeaker {
  TtsSpeaker._(this._tts) {
    _tts.setCompletionHandler(_focus.endUtterance);
    _tts.setCancelHandler(_focus.endUtterance);
    _tts.setErrorHandler((_) => _focus.endUtterance());
  }

  final FlutterTts _tts;
  final _focus = SpeechFocus();

  // 삼성 TTS 는 다른 앱에서 쓸 수 없다(2025-06 업데이트부터). 구글 엔진이 있으면 그걸 쓴다.
  static const _googleEngine = 'com.google.android.tts';
  static const _locale = 'ko-KR';

  /// [voiceName] 은 loadVoices 가 준 목소리의 id 다. 비었거나 폰에 없는 이름이면 엔진의 기본 목소리로 읽는다.
  static Future<TtsSpeaker?> create({String voiceName = ''}) async {
    try {
      final tts = await _openEngine();
      if (await tts.isLanguageAvailable(_locale) != true) return null;
      await tts.setLanguage(_locale);
      if (voiceName.isNotEmpty) {
        await tts.setVoice({'name': voiceName, 'locale': _locale});
      }
      await tts.setQueueMode(1); // 이어서 읽기 — 앞 문장을 자르지 않는다
      await tts.setAudioAttributesForNavigation(); // 발화를 내비게이션 안내 음성으로 낸다
      return TtsSpeaker._(tts);
    } catch (e) {
      if (kDebugMode) debugPrint('phone voice open failed: $e');
      return null; // 플러그인·엔진 없음
    }
  }

  /// 음성 엔진에 받아져 있어 인터넷 없이 읽는 한국어 목소리. 언어 기본값을 가리키는 이름("ko-KR-language")은 뺀다.
  static Future<List<GuideVoice>> loadVoices() async {
    try {
      final tts = await _openEngine();
      final voices = (await tts.getVoices) as List<dynamic>? ?? const [];
      final names = [
        for (final voice in voices.cast<Map<dynamic, dynamic>>())
          if (voice['locale'] == _locale &&
              voice['network_required'] == '0' &&
              !'${voice['features']}'.contains('notInstalled') &&
              !'${voice['name']}'.endsWith('-language'))
            voice['name'] as String,
      ]..sort();
      return [
        for (final (i, name) in names.indexed)
          GuideVoice(
            id: name,
            name: '폰 음성 ${i + 1}',
            group: GuideVoiceGroup.phone,
          ),
      ];
    } catch (e) {
      if (kDebugMode) debugPrint('phone voices read failed: $e');
      return const []; // 플러그인·엔진 없음
    }
  }

  static Future<FlutterTts>? _engine;

  // setEngine 은 부를 때마다 언어와 목소리를 잃은 새 엔진으로 바꾼다. 안내 중에 목소리 목록을 읽어도 안내의 목소리가
  // 풀리지 않게 연 엔진을 함께 쓴다. 그 엔진이 한국어를 읽지 못하면(엔진 앱이 업데이트되거나 죽은 뒤 등) 다시 연다.
  static Future<FlutterTts> _openEngine() async {
    final opened = _engine;
    if (opened != null && await _isUsable(opened)) return opened;
    // 확인을 기다리는 동안 다른 호출이 먼저 다시 열었으면 그 엔진을 쓴다.
    if (identical(_engine, opened)) _engine = _launchEngine();
    return _engine!;
  }

  static Future<bool> _isUsable(Future<FlutterTts> engine) async {
    try {
      return await (await engine).isLanguageAvailable(_locale) == true;
    } catch (e) {
      if (kDebugMode) debugPrint('speech engine check failed: $e');
      return false;
    }
  }

  static Future<FlutterTts> _launchEngine() async {
    final tts = FlutterTts();
    final engines = (await tts.getEngines) as List<dynamic>? ?? const [];
    if (engines.contains(_googleEngine)) await tts.setEngine(_googleEngine);
    return tts;
  }

  @override
  Speak get speak => (text) async {
    _focus.beginUtterance(); // beginUtterance 는 기다리지 않는다 — _tts.speak 가 부른 순서대로 큐에 들어간다
    try {
      if (await _tts.speak(text) != 1) {
        _focus.endUtterance(); // 큐에 넣지 못하면 끝 콜백이 오지 않는다
      }
    } catch (e) {
      if (kDebugMode) debugPrint('phone voice speak failed: $e');
      _focus.endUtterance(); // 한 문장을 못 읽어도 안내는 이어간다
    }
  };

  @override
  Future<void> stop() async {
    try {
      await _tts.stop();
    } catch (e) {
      // 종료 중이라 무시
      if (kDebugMode) debugPrint('phone voice stop failed: $e');
    }
    _focus.reset();
  }

  @override
  Future<void> close({bool keepSpeech = false}) async {
    if (!keepSpeech) await stop();
  }
}
