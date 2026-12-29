import 'package:flutter/material.dart';

import '../api_client.dart';
import '../auth/google_login.dart';
import '../auth/token_storage.dart';
import '../build_environment.dart';
import '../failure_message.dart';
import '../guide/active_guide.dart';
import '../guide/guide_overlay.dart';
import '../guide/voice/guide_voice.dart';
import '../guide/voice/voice_catalog.dart';
import '../theme/app_icons.dart';
import 'settings_store.dart';
import 'voice_picker_screen.dart';

/// 서버 주소와 로그인, 음성 안내와 목소리, 다른 앱 위 미니 지도, 따릉이 이용권 설정. "연결 확인" 은 /health(무인증)와
/// /users/me·/users/me/speed(인증)를 실제로 호출한다.
/// prod flavor 는 서버 주소가 빌드에 고정돼 읽기 전용이고 개발용 토큰 칸이 없다(BuildEnvironment).
class SettingsScreen extends StatefulWidget {
  const SettingsScreen({
    super.key,
    required this.initial,
    this.login = _loginWithGoogle,
    this.settingsStore = const SettingsStore(),
  });

  final Settings initial;
  final SettingsStore settingsStore;

  /// Google 로그인 실행. 기본은 GoogleLogin(계정 선택창이 시스템 UI 라 테스트에서 바꿔 끼운다).
  final Future<String?> Function(ApiClient api) login;

  static Future<String?> _loginWithGoogle(ApiClient api) =>
      GoogleLogin(api).signIn();

  @override
  State<SettingsScreen> createState() => _SettingsScreenState();
}

/// 연결 확인용 ApiClient 의 토큰 저장소. 확인은 저장하지 않은 칸의 값으로 하므로 서버가 연장한 토큰을 저장소에
/// 쓰지 않고 토큰 칸에만 넣는다. 저장은 "저장" 버튼이 한다.
final class _UnsavedTokenStorage implements TokenStorage {
  const _UnsavedTokenStorage();

  @override
  Future<String?> read() async => null;

  @override
  Future<void> write(String token) async {}

  @override
  Future<void> delete() async {}
}

class _SettingsScreenState extends State<SettingsScreen> {
  late final TextEditingController _url = TextEditingController(
    text: widget.initial.baseUrl,
  );
  late final TextEditingController _token = TextEditingController(
    text: widget.initial.token,
  );
  String _status = '';
  bool _busy = false;
  late bool _voiceGuide = widget.initial.voiceGuide;
  late String _voiceId = widget.initial.voiceId;
  String _voiceName = '';
  late bool _overlayGuide = widget.initial.overlayGuide;
  late double _overlayOpacity = widget.initial.overlayOpacity;
  late int _bikeLimitMinutes = widget.initial.bikeLimitMinutes;

  @override
  void initState() {
    super.initState();
    // 안내 중 미니 지도 손잡이로 바꾼 값은 저장소에만 있고 initial(앱 시작 때 읽은 값)에는 없다.
    SettingsStore.loadOverlayOpacity().then((value) {
      if (mounted) setState(() => _overlayOpacity = value);
    });
    _showVoiceName();
  }

  /// 저장된 목소리의 이름을 보여 준다. 폰에서 지웠거나 이 빌드에 없는 목소리면 실제로 읽게 될 폰 기본 음성을 보여 준다.
  Future<void> _showVoiceName() async {
    final voice = (await loadGuideVoices()).firstWhere(
      (voice) => voice.id == _voiceId,
      orElse: () => GuideVoice.phoneDefault,
    );
    if (mounted) setState(() => _voiceName = voice.name);
  }

  Future<void> _pickVoice() => Navigator.push(
    context,
    MaterialPageRoute<void>(
      builder: (_) => VoicePickerScreen(
        selectedId: _voiceId,
        onSelected: (voice) => setState(() {
          _voiceId = voice.id;
          _voiceName = voice.name;
        }),
      ),
    ),
  );

  Settings get _current => Settings(
    baseUrl: normalizeBaseUrl(_url.text),
    token: _token.text.trim(),
    voiceGuide: _voiceGuide,
    voiceId: _voiceId,
    overlayGuide: _overlayGuide,
    overlayOpacity: _overlayOpacity,
    bikeLimitMinutes: _bikeLimitMinutes,
  );

  /// 켜기·끄기 모두 "저장" 때 진행 중인 안내에 반영된다(_saveCurrent). 여기서는 권한만 확인한다.
  Future<void> _setOverlayGuide(bool value) async {
    if (!value) {
      setState(() => _overlayGuide = false);
      return;
    }
    setState(() => _busy = true);
    final allowed = await GuideOverlayPlatform.requestPermission();
    if (!mounted) return;
    setState(() {
      _busy = false;
      _overlayGuide = allowed;
      _status = allowed ? '다른 앱 위 미니 지도 권한이 허용됐습니다.' : '다른 앱 위 표시 권한이 필요합니다.';
    });
  }

  Future<String> _fetchServerSummary(ApiClient api) async {
    final health = await api.fetchHealth();
    await api.fetchMe();
    final speeds = await api.fetchMySpeed();
    return '서버에 연결됐습니다(버전 ${health['version'] ?? '?'})\n'
        '내 속도 — 걷기 ${speeds['walk']?.label} · 자전거 ${speeds['bicycle']?.label}';
  }

  Future<void> _check() async {
    setState(() {
      _busy = true;
      _status = '확인 중…';
    });
    final settings = _current;
    final api = ApiClient(
      baseUrl: settings.baseUrl,
      token: settings.token,
      tokenStorage: const _UnsavedTokenStorage(),
    );
    if (settings.baseUrl.isEmpty) {
      setState(() {
        _busy = false;
        _status = '서버 주소를 먼저 입력하세요';
      });
      return;
    }
    await _reportServerCheck(api, settings);
  }

  Future<void> _reportServerCheck(ApiClient api, Settings settings) async {
    // 실패 원인을 구분해 보여 준다: 주소에 닿지 않음 / 토큰 없음·만료 / 그 외.
    // 허용목록 밖 계정은 토큰을 받지 못해 여기서는 401 이다. 그 안내는 _loginGoogle 이 한다.
    try {
      final summary = await _fetchServerSummary(api);
      if (!mounted) return;
      setState(() => _status = summary);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(
        () => _status = switch (e.status) {
          401 =>
            BuildEnvironment.isProduction
                ? '로그인이 필요합니다. Google 계정으로 로그인하세요.'
                : '서버는 닿았지만 토큰이 없거나 만료됨 — Google 로그인(개발은 devtoken)으로 다시 받으세요',
          _ => describeFailure(e),
        },
      );
    } catch (e) {
      if (!mounted) return;
      setState(
        () => _status =
            '${describeFailure(e)}\n서버 주소가 맞는지 확인하세요: ${settings.baseUrl}',
      );
    } finally {
      if (mounted) {
        setState(() {
          // 서버가 확인 요청에 토큰을 연장해 줬으면 칸을 바꿔 "저장" 때 새 토큰이 저장되게 한다.
          if (api.token != settings.token) _token.text = api.token;
          _busy = false;
        });
      }
    }
  }

  /// Google 계정으로 로그인해 받은 서버 JWT 를 토큰 칸에 넣고 저장한 뒤, _save 와 같이 새 설정을 돌려주며 화면을 닫는다.
  Future<void> _loginGoogle() async {
    final baseUrl = _current.baseUrl;
    if (baseUrl.isEmpty) {
      setState(() => _status = '서버 주소를 먼저 입력하세요');
      return;
    }
    setState(() {
      _busy = true;
      _status = 'Google 로그인 중…';
    });
    try {
      final token = await widget.login(ApiClient(baseUrl: baseUrl, token: ''));
      if (!mounted) return;
      if (token == null) {
        setState(() => _status = '로그인 취소');
        return;
      }
      _token.text = token;
      await _saveCurrent();
      if (!mounted) return;
      Navigator.pop(context, _current);
    } on ApiException catch (e) {
      if (!mounted) return;
      // 403 = 서버 허용목록(AUTH_ALLOWED_EMAILS) 밖 계정. 토큰이 발급되지 않으므로 여기서만 알려 줄 수 있다.
      setState(
        () => _status = switch (e.status) {
          403 => '로그인 실패: 이 계정은 이 서버를 쓸 수 없습니다',
          401 => '로그인 실패: ${e.message}', // 토큰 없이 부르므로 만료가 아니라 서버가 거절한 이유다
          _ => '로그인 실패: ${describeFailure(e)}',
        },
      );
    } on GoogleLoginException catch (e) {
      if (!mounted) return;
      setState(() => _status = '로그인 실패: ${e.message}');
    } catch (e) {
      if (!mounted) return;
      setState(() => _status = '로그인 실패: ${describeFailure(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// 화면의 값을 저장하고, 안내가 진행 중이면 미니 지도와 음성 설정을 그 안내에 바로 반영한다. 음성은 읽던 문장이
  /// 끊기므로 바뀐 때만 한다.
  Future<void> _saveCurrent() async {
    await widget.settingsStore.save(_current);
    final guide = ActiveGuide.instance.current;
    await guide?.refreshOverlaySetting();
    if (_voiceGuide != widget.initial.voiceGuide ||
        _voiceId != widget.initial.voiceId) {
      await guide?.refreshVoiceSetting();
    }
  }

  Future<void> _save() async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await _saveCurrent();
      if (!mounted) return;
      Navigator.pop(context, _current);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  void dispose() {
    _url.dispose();
    _token.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('설정')),
      body: SafeArea(
        bottom: false,
        child: ListView(
          padding: EdgeInsets.fromLTRB(
            16,
            16,
            16,
            16 + MediaQuery.paddingOf(context).bottom,
          ),
          children: [
            _buildServerField(),
            const SizedBox(height: 12),
            FilledButton.tonalIcon(
              onPressed: _busy ? null : _loginGoogle,
              icon: const Icon(AppIcons.login),
              label: const Text('Google 계정으로 로그인'),
            ),
            const SizedBox(height: 12),
            // 개발용 토큰 붙여넣기는 dev 에만. prod 는 Google 로그인이 채운 토큰만 보이지 않게 들고 있다.
            if (!BuildEnvironment.isProduction) _buildTokenField(),
            const SizedBox(height: 8),
            ..._buildGuideOptions(),
            ..._buildBikePass(),
            const SizedBox(height: 8),
            _buildButtons(),
            const SizedBox(height: 12),
            Text(_status),
          ],
        ),
      ),
    );
  }

  Widget _buildServerField() {
    return TextField(
      controller: _url,
      readOnly: BuildEnvironment.isProduction,
      decoration: InputDecoration(
        labelText: '서버 주소',
        helperText: BuildEnvironment.isProduction
            ? '바꿀 수 없습니다'
            : '개발 스택 — 폰: http://<PC>.<tailnet>.ts.net:8082 · 에뮬레이터: http://10.0.2.2:8082 · '
                  'USB(adb reverse): http://127.0.0.1:8082',
        errorText: BuildEnvironment.isProduction && _url.text.isEmpty
            ? '빌드에 서버 주소가 없습니다(env.prod.json 의 API_BASE_URL)'
            : null,
      ),
      keyboardType: TextInputType.url,
    );
  }

  Widget _buildTokenField() {
    return TextField(
      controller: _token,
      decoration: const InputDecoration(
        labelText: '토큰(JWT)',
        helperText: 'Google 로그인이 채운다. 개발용: PC 에서 go run ./cmd/devtoken <이름> 으로 발급해 붙여 넣기',
      ),
      maxLines: 3,
    );
  }

  List<Widget> _buildGuideOptions() {
    return [
      SwitchListTile(
        contentPadding: EdgeInsets.zero,
        title: const Text('음성 안내'),
        subtitle: const Text('안내 중 구간 전환·방향 전환·하차를 소리로 읽어 줍니다'),
        value: _voiceGuide,
        onChanged: _busy
            ? null
            : (value) => setState(() => _voiceGuide = value),
      ),
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: const Text('안내 목소리'),
        subtitle: Text(_voiceName),
        trailing: const Icon(AppIcons.chevronRight),
        enabled: !_busy && _voiceGuide,
        onTap: _pickVoice,
      ),
      SwitchListTile(
        contentPadding: EdgeInsets.zero,
        title: const Text('다른 앱 위 미니 지도'),
        subtitle: const Text(
          '안내 중 다른 앱으로 이동하면 반투명 지도와 다음 행동을 표시합니다. 터치는 아래 앱으로 전달됩니다.',
        ),
        value: _overlayGuide,
        onChanged: _busy ? null : _setOverlayGuide,
      ),
      _buildOpacitySlider(),
    ];
  }

  Widget _buildOpacitySlider() {
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text('미니 지도 진하기 ${Settings.toOverlayPercent(_overlayOpacity)}%'),
      subtitle: Slider(
        value: Settings.toOverlayPercent(_overlayOpacity).toDouble(),
        min: Settings.minOverlayPercent.toDouble(),
        max: 100,
        divisions: 19,
        label: '${Settings.toOverlayPercent(_overlayOpacity)}%',
        onChanged: _busy || !_overlayGuide
            ? null
            : (value) => setState(
                () => _overlayOpacity = Settings.toOverlayAlpha(value),
              ),
        // 안내 중이면 떠 있는 창에 바로 반영된다(저장은 "저장" 버튼).
        onChangeEnd: (value) =>
            GuideOverlayPlatform.setOpacity(Settings.toOverlayAlpha(value)),
      ),
    );
  }

  List<Widget> _buildBikePass() {
    return [
      const ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text('따릉이 이용권'),
        subtitle: Text('대여 1회가 이용권 시간을 넘으면 중간 대여소에서 반납하고 다시 빌리는 경로로 찾습니다'),
      ),
      SegmentedButton<int>(
        segments: [
          for (final limitMinutes in Settings.bikeLimitChoices)
            ButtonSegment(
              value: limitMinutes,
              label: Text('${limitMinutes ~/ 60}시간권'),
            ),
        ],
        selected: {_bikeLimitMinutes},
        showSelectedIcon: false,
        onSelectionChanged: _busy
            ? null
            : (selection) =>
                  setState(() => _bikeLimitMinutes = selection.first),
      ),
    ];
  }

  Widget _buildButtons() {
    return Row(
      children: [
        OutlinedButton(
          onPressed: _busy ? null : _check,
          child: const Text('연결 확인'),
        ),
        const SizedBox(width: 12),
        FilledButton(onPressed: _busy ? null : _save, child: const Text('저장')),
      ],
    );
  }
}
