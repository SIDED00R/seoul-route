import 'dart:convert';

import 'package:flutter/services.dart';

import 'app_voice_speaker.dart';
import 'guide_voice.dart';
import 'tts_speaker.dart';
import 'voice_speaker.dart';

/// 고를 수 있는 목소리 전부. 모델을 담지 않은 빌드에는 폰 음성만 있다.
Future<List<GuideVoice>> loadGuideVoices() async => [
  GuideVoice.phoneDefault,
  ...await TtsSpeaker.loadVoices(),
  if (await AppVoiceSpeaker.isInstalled()) ...await _loadAppVoices(),
];

Future<List<GuideVoice>> _loadAppVoices() async {
  final json = jsonDecode(
    await rootBundle.loadString('assets/voices/voices.json'),
  ) as List<dynamic>;
  return [
    for (final voice in json)
      GuideVoice.fromJson(voice as Map<String, dynamic>),
  ];
}

/// [voiceId] 목소리로 읽는 VoiceSpeaker 를 만든다. 그 목소리를 쓸 수 없으면 폰 기본 음성으로 읽고, 그것도 없으면 null 이다.
Future<VoiceSpeaker?> createVoiceSpeaker(String voiceId) async {
  for (final voice in await _loadAppVoices()) {
    if (voice.id != voiceId) continue;
    final speaker = await AppVoiceSpeaker.create(voice);
    if (speaker != null) return speaker;
  }
  // 앞서 앱에 담은 목소리로 읽었으면 그 모델이 메모리에 남아 있다.
  await AppVoiceSpeaker.unload();
  return TtsSpeaker.create(voiceName: voiceId);
}
