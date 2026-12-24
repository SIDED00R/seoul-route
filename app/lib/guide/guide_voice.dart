import 'voice_guide.dart';

/// 목소리 목록의 묶음. 이름은 assets/voices/voices.json 의 group 과 같다.
enum GuideVoiceGroup {
  phone('폰 음성'),
  basic('기본 목소리'),
  character('캐릭터');

  const GuideVoiceGroup(this.label);

  final String label;
}

/// 안내를 읽는 목소리 하나. id 는 설정에 저장하는 값이고, 폰 음성이면 음성 엔진이 쓰는 이름이다.
/// speed·pitch 는 앱에 담은 목소리의 말 빠르기와 높이 배율이다.
class GuideVoice {
  const GuideVoice({
    required this.id,
    required this.name,
    required this.group,
    this.note = '',
    this.speed = 1,
    this.pitch = 1,
  });

  factory GuideVoice.fromJson(Map<String, dynamic> json) => GuideVoice(
    id: json['id'] as String,
    name: json['name'] as String,
    group: GuideVoiceGroup.values.byName(json['group'] as String),
    note: json['note'] as String,
    speed: (json['speed'] as num?)?.toDouble() ?? 1,
    pitch: (json['pitch'] as num?)?.toDouble() ?? 1,
  );

  /// 폰의 음성 엔진이 기본으로 쓰는 목소리. 고른 목소리를 쓸 수 없을 때도 이것으로 읽는다.
  static const phoneDefault = GuideVoice(
    id: '',
    name: '폰 기본 음성',
    group: GuideVoiceGroup.phone,
  );

  final String id;
  final String name;
  final GuideVoiceGroup group;
  final String note;
  final double speed;
  final double pitch;
}

/// 안내 문장을 소리로 읽는 것. stop 은 읽던 문장과 기다리던 문장을 버리고, close 는 멈춘 뒤 쓰던 메모리까지 놓는다.
/// close 의 keepSpeech 가 참이면 이미 맡긴 문장은 끝까지 읽는다.
abstract interface class VoiceSpeaker {
  Speak get speak;
  Future<void> stop();
  Future<void> close({bool keepSpeech = false});
}
