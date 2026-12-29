import 'package:flutter/material.dart';

import '../guide/active_guide.dart';
import '../guide/voice/guide_voice.dart';
import '../guide/voice/voice_catalog.dart';
import '../guide/voice/voice_speaker.dart';
import '../theme/app_theme.dart';

/// 안내 목소리를 고르는 화면. 고르면 그 목소리로 안내 문장 하나를 들려주고 onSelected 로 알린다.
class VoicePickerScreen extends StatefulWidget {
  const VoicePickerScreen({
    super.key,
    required this.selectedId,
    required this.onSelected,
  });

  final String selectedId;
  final ValueChanged<GuideVoice> onSelected;

  @override
  State<VoicePickerScreen> createState() => _VoicePickerScreenState();
}

class _VoicePickerScreenState extends State<VoicePickerScreen> {
  static const _sample = '2호선을 타고 3정거장 뒤 강남역에서 내리세요';

  final Future<List<GuideVoice>> _voices = loadGuideVoices();
  late String _selectedId = widget.selectedId;
  bool _preparing = false;
  int _lastRequest = 0;
  VoiceSpeaker? _speaker;

  Future<void> _select(GuideVoice voice) async {
    final request = ++_lastRequest;
    widget.onSelected(voice);
    setState(() {
      _selectedId = voice.id;
      _preparing = true;
    });
    await _speaker?.stop();
    final speaker = await createVoiceSpeaker(voice.id);
    if (!mounted) return _finishPreview(speaker);
    // 준비하는 동안 또 눌렀으면 마지막에 누른 것만 읽는다.
    if (request != _lastRequest) return;
    _speaker = speaker;
    setState(() => _preparing = false);
    await speaker?.speak(_sample);
  }

  /// 음성 엔진과 모델은 안내와 함께 쓴다. 미리 듣기를 끝내면 진행 중인 안내가 제 목소리를 다시 준비하게 한다.
  static Future<void> _finishPreview(VoiceSpeaker? speaker) async {
    if (speaker == null) return;
    await speaker.close();
    await ActiveGuide.instance.current?.refreshVoiceSetting();
  }

  @override
  void dispose() {
    _finishPreview(_speaker);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('안내 목소리')),
    body: FutureBuilder(
      future: _voices,
      builder: (context, snapshot) {
        final voices = snapshot.data;
        if (voices == null) {
          return const Center(child: CircularProgressIndicator());
        }
        return RadioGroup<String>(
          // 저장된 목소리가 이 폰이나 빌드에 없으면 실제로 읽게 될 폰 기본 음성을 고른 것으로 보여 준다.
          groupValue: voices.any((voice) => voice.id == _selectedId)
              ? _selectedId
              : GuideVoice.phoneDefault.id,
          onChanged: (id) =>
              _select(voices.firstWhere((voice) => voice.id == id)),
          child: ListView(
            padding: EdgeInsets.only(
              bottom: 16 + MediaQuery.paddingOf(context).bottom,
            ),
            children: [
              for (final group in GuideVoiceGroup.values)
                ..._buildGroup(
                  group,
                  voices.where((voice) => voice.group == group),
                ),
            ],
          ),
        );
      },
    ),
  );

  List<Widget> _buildGroup(
    GuideVoiceGroup group,
    Iterable<GuideVoice> voices,
  ) => [
    if (voices.isNotEmpty)
      Padding(
        padding: const EdgeInsets.fromLTRB(16, 20, 16, 4),
        child: Text(group.label, style: AppTextStyles.sectionTitle),
      ),
    for (final voice in voices)
      // RadioListTile 은 이미 고른 줄을 누르면 알리지 않는다. 다시 들을 수 있게 줄 전체의 누르기를 따로 받는다.
      ListTile(
        leading: Radio<String>(value: voice.id),
        title: Text(voice.name),
        subtitle: voice.note.isEmpty ? null : Text(voice.note),
        onTap: () => _select(voice),
        trailing: _preparing && voice.id == _selectedId
            ? const SizedBox.square(
                dimension: 20,
                child: CircularProgressIndicator(strokeWidth: 2),
              )
            : null,
      ),
  ];
}
