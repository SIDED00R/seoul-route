import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'audio_focus.dart';
import 'guide_voice.dart';
import 'spoken_korean.dart';
import 'voice_guide.dart';

/// 앱에 담은 목소리로 안내를 읽는다. 소리는 폰 안에서 만들고 재생한다(네이티브 GuideVoicePlayer).
class AppVoiceSpeaker implements VoiceSpeaker {
  AppVoiceSpeaker._(this._voice);

  static const _channel = MethodChannel('seoul_route/guide_voice');

  final GuideVoice _voice;
  final _focus = SpeechFocus(
    duck: AudioFocus.duck,
    release: AudioFocus.release,
  );

  /// 음성 모델을 담아 빌드한 앱인지.
  static Future<bool> isInstalled() => _invoke('isInstalled');

  /// 모델을 메모리에 올리고 읽을 준비를 한다. 그 목소리를 쓸 수 없으면 null 이다.
  static Future<AppVoiceSpeaker?> create(GuideVoice voice) async =>
      await _invoke('prepare', {'voice': voice.id})
      ? AppVoiceSpeaker._(voice)
      : null;

  /// 모델을 메모리에서 내린다. 이미 맡긴 문장은 끝까지 읽는다.
  static Future<void> unload() => _invoke('unload');

  @override
  Speak get speak => (text) async {
    _focus.beginUtterance();
    // 네이티브는 다 읽은 뒤에 답한다. 안내가 그동안 멈추지 않게 기다리지 않는다.
    unawaited(
      _invoke('speak', {
        'text': spellSpokenKorean(text),
        'voice': _voice.id,
        'speed': _voice.speed,
        'pitch': _voice.pitch,
      }).whenComplete(_focus.endUtterance),
    );
  };

  @override
  Future<void> stop() async {
    await _invoke('stop');
    _focus.reset();
  }

  @override
  Future<void> close({bool keepSpeech = false}) async {
    if (!keepSpeech) await stop();
    await unload();
  }

  static Future<bool> _invoke(
    String method, [
    Map<String, Object>? arguments,
  ]) async {
    try {
      return await _channel.invokeMethod<bool>(method, arguments) ?? false;
    } on PlatformException catch (e) {
      if (kDebugMode) debugPrint('guide voice $method failed: $e');
      return false;
    } on MissingPluginException {
      return false; // 테스트처럼 네이티브가 없는 곳
    }
  }
}
