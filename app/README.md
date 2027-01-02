# seoul-route Android 앱

Flutter 클라이언트입니다. Android만 지원하며 경로 계산, 장소 검색, 로그인은 루트의 Go API를 사용합니다. 지도는 카카오 지도 SDK로 그리고, 카카오 지도를 쓸 수 없으면 Go API가 전달하는 VWorld 타일로 그립니다.

## 실행

요구 환경은 Flutter 3.47.4, Android API 36, Gradle JDK 21입니다.

```powershell
flutter pub get
flutter analyze
flutter test
flutter run --flavor dev
```

## 개발계와 운영 분리 (flavor)

앱은 Android product flavor 두 개로 빌드합니다. `--flavor`를 빼면 Gradle이 빌드를 거부합니다.

| | `dev` | `prod` |
|---|---|---|
| 패키지와 이름 | `kr.seoulroute.seoul_route.dev`, 서울 길찾기 Dev | `kr.seoulroute.seoul_route`, 서울 길찾기 |
| 붙는 서버 | 개발 스택(`deploy/compose.dev.yml`, 8082). 설정 화면에서 바꿀 수 있음 | 빌드에 박힌 `API_BASE_URL`(운영 스택 8081). 설정 화면은 읽기 전용 |
| 인증 | Google 로그인 또는 devtoken 붙여넣기 | Google 로그인만. 첫 실행 때 이전 앱이 남긴 토큰을 버리므로 한 번 다시 로그인한다 |
| 실행 | `flutter run --flavor dev` | `flutter build apk --flavor prod --target-platform android-arm64 --dart-define-from-file=env.prod.json` |

두 앱은 패키지가 달라 한 폰에 같이 설치됩니다. prod APK에는 arm64 라이브러리만 들어갑니다. `env.prod.json`은 `env.prod.json.example`을 복사해 운영 API 주소(Tailscale 호스트명 URL)와 카카오 네이티브 앱 키를 넣고, 커밋하지 않습니다. `API_BASE_URL` 없이 prod를 빌드하면 설정 화면이 "빌드에 서버 주소가 없습니다"라고 알립니다.

dev flavor 의 API 주소(처음엔 비어 있어 홈이 입력을 요구합니다. "연결 확인"은 실패 원인을 주소 미도달과 토큰 없음으로 구분해 보여 주고, 허용목록 밖 계정은 Google 로그인 단계에서 알려 줍니다):

| 환경 | API 주소 |
|---|---|
| 폰(Tailscale) | `http://<PC 호스트명>.<tailnet>.ts.net:8082` |
| Android 에뮬레이터 | `http://10.0.2.2:8082` |
| USB 실기기 | `adb reverse tcp:8082 tcp:8082` 후 `http://127.0.0.1:8082` |

Compose는 API를 `127.0.0.1`에만 공개하므로 같은 Wi-Fi의 사설 IP로 직접 연결할 수 없습니다.

## Google 로그인

같은 Google Cloud 프로젝트에 다음 OAuth client가 필요합니다.

1. 웹 client ID를 루트 `.env`(운영)와 `.env.dev`(개발)의 `GOOGLE_OAUTH_CLIENT_ID`에 설정합니다(같은 값이어도 됩니다).
2. Android client를 flavor 마다 만듭니다: 운영 `kr.seoulroute.seoul_route`, 개발 `kr.seoulroute.seoul_route.dev`. 둘 다 앱 서명 SHA-1이 필요합니다.
3. 동의 화면이 테스트 상태라면 사용할 계정(실제 계정과 테스트 계정)을 테스트 사용자에 추가합니다.
4. 서버의 `AUTH_ALLOWED_EMAILS`에 운영은 실제 계정, 개발은 테스트 계정만 넣고 API를 재시작합니다. 목록 밖 계정은 로그인 403.

디버그 서명 SHA-1은 다음 명령으로 확인합니다.

```powershell
keytool -list -v -keystore $env:USERPROFILE\.android\debug.keystore -alias androiddebugkey -storepass android
```

## 개발 토큰

Google 로그인 없이 개발할 때는 개발 스택을 띄운 뒤 JWT를 발급해 dev 앱의 설정 화면에 붙여 넣습니다. `devtoken`은 루트 `.env`(운영)를 읽으므로, 개발 DB 주소와 `.env.dev`의 `JWT_SECRET`을 환경변수로 덮어쓰고 발급한 뒤 지웁니다. 레포 루트에서 실행합니다.

```powershell
Push-Location backend
$env:DATABASE_URL = 'postgres://seoul:seoul@localhost:5433/seoul_route?sslmode=disable'
$env:JWT_SECRET = (Select-String -Path ../.env.dev -Pattern '^JWT_SECRET=(.+)$').Matches[0].Groups[1].Value.Trim("'")
go run ./cmd/devtoken local-user
Remove-Item Env:DATABASE_URL, Env:JWT_SECRET
Pop-Location
```

## 카카오 지도

홈, 경로, 안내 화면의 지도는 카카오 지도 Android SDK(`kakao_map_sdk` 패키지)입니다. 빌드에 `KAKAO_NATIVE_APP_KEY`가 없거나 카카오가 인증을 거절하면 VWorld 타일로 그립니다. 다른 앱 위에 뜨는 미니 지도는 늘 VWorld 타일입니다.

[카카오 디벨로퍼스](https://developers.kakao.com)에서 다음을 설정합니다.

1. 앱의 제품 설정에서 카카오맵 사용을 켭니다.
2. 네이티브 앱 키에 Android 패키지(`kr.seoulroute.seoul_route`, `kr.seoulroute.seoul_route.dev`)와 키 해시를 등록합니다. 키 해시는 앱 서명 SHA-1을 base64로 적은 값입니다.
3. 네이티브 앱 키를 `env.prod.json`의 `KAKAO_NATIVE_APP_KEY`에 넣습니다. 서버가 쓰는 REST API 키와 다른 키입니다.

dev flavor에서도 카카오 지도를 쓰려면 `--dart-define-from-file=env.prod.json`을 붙입니다. dev는 이 파일의 서버 주소를 쓰지 않습니다.

SDK에는 ARM용 라이브러리만 있습니다. 키를 넣은 빌드를 x86_64로 설치하면 앱이 켜지자마자 꺼집니다. x86_64 에뮬레이터에서 카카오 지도를 보려면 ARM용으로 빌드하고 ARM으로 설치합니다.

```powershell
flutter build apk --flavor dev --target-platform android-arm64 --dart-define-from-file=env.prod.json
adb install -r --abi arm64-v8a build\app\outputs\flutter-apk\app-dev-release.apk
```

SDK는 인증 요청을 네이티브 앱 키까지 기기 로그(`K3fAApi` 태그)에 찍습니다. `adb logcat` 출력을 붙여 넣을 때는 이 태그를 뺍니다.

## 안내 목소리

설정의 "안내 목소리"에서 폰 음성, 기본 목소리 10개, 캐릭터 10개 중 하나를 고릅니다. 기본 목소리와 캐릭터는 앱에 담은 음성 모델이 폰 안에서 만들며 인터넷을 쓰지 않습니다. 고른 목소리를 쓸 수 없으면 폰 기본 음성으로 읽습니다.

모델은 용량이 커서 저장소에 없습니다. 앱을 빌드하기 전에 한 번 만듭니다(약 180MB). 만들지 않고 빌드한 앱에는 폰 음성만 나옵니다.

```powershell
pip install numpy onnx onnxruntime
python tool/build_voice_assets.py
```

목소리를 더하거나 고치려면 `assets/voices/voices.json`을 바꾸고 스크립트를 다시 돌립니다. `base`는 Supertonic의 목소리, `blend`는 섞을 다른 목소리와 그 비율, `adjustments`는 나이와 들뜬 정도 같은 조절값의 세기, `pitch`와 `speed`는 재생할 때의 높이와 빠르기입니다.

모델은 [Supertonic 3](https://huggingface.co/Supertone/supertonic-3)(OpenRAIL-M), 조절값은 [supertonic-voicelab](https://github.com/franciscocarloserra/supertonic-voicelab)(MIT)입니다.

## Android 권한

| 권한 | 용도 |
|---|---|
| 위치 | 현재 위치, 안내 추적, 속도 학습 |
| foreground service/location | 백그라운드 위치 수집 |
| 알림 | 안내 포그라운드 서비스 표시, 나갈 시각 알림 |
| 정확한 알람, 부팅 완료 수신 | 나갈 시각 알림을 제때 울리고 폰을 다시 켜도 유지 |
| 활동 인식 | 수단과 맞지 않는 샘플 제외, 아직 타고 있을 때 구간 넘김 보류 |
| wake lock | 안내 위치 스트림 유지 |
| 다른 앱 위에 표시 | 다른 앱 사용 중 미니 지도와 안내 표시(선택) |

알림, 활동 인식, 다른 앱 위에 표시 권한을 거부해도 안내는 계속되지만 관련 표시와 필터가 빠집니다. 위치 권한이나 위치 서비스가 없으면 안내를 시작할 수 없습니다. 미니 지도를 켜는 방법과 손잡이 조작은 [안내 내비게이션](../docs/guide-navigation.md#다른-앱-위-미니-지도)에 있습니다.

## 구조

```text
lib/home_screen.dart        홈(지도 위의 검색창, 자주 가는 곳, 안내 카드와 최근 목적지 시트)
lib/api_client.dart         서버 HTTP 호출
lib/application_task.dart   안내 중 뒤로가기 때 앱을 뒤로 보내는 Android 채널
lib/build_environment.dart  빌드 때 정해지는 flavor 와 서버 주소
lib/failure_message.dart    서버 호출이 실패한 이유를 화면에 보일 문장으로 바꾸기
lib/geometry.dart           좌표 사이 거리와 선까지의 거리
lib/display_format.dart     화면에 보일 시각, 거리, 체류 시간
lib/auth/       Google 로그인과 JWT 저장
lib/departure/  나갈 시각 알림과 그 단추, 홈의 표시
lib/guide/      안내 세션과 안내 화면, 홈의 안내 카드, 알림, 미니 지도
lib/guide/progress/     지금 구간과 걸음, 정차, 승차와 도착 판정
lib/guide/deviation/    계획과 다르게 움직였는지 판정과 다시 찾기
lib/guide/instruction/  지금 할 일과 다음 할 일 문구, 다음 열차와 버스
lib/guide/voice/        안내 문장 읽기와 목소리
lib/guide/sensing/      기압과 활동 인식으로 하는 판정(지상과 지하, 탈것, 건물 나오기)
lib/guide/trace/        위치 샘플 업로드와 못 보낸 샘플 보관, 속도 프로파일
lib/itinerary/  경로 결과의 여정과 구간, OTP 경로선 풀기, 구간의 색과 이름
lib/location/   현재 위치 선택
lib/map/        여러 화면이 같이 쓰는 지도(카카오 지도와 VWorld 타일), 경로선, 표시, 지도 위 버튼과 시트
lib/place/      장소 검색 결과와 검색 화면, 자주 가는 곳과 그 화면
lib/plan/       경로 찾기 요청과 그 조건(곳, 시각, 수단, 체류)을 고르는 위젯, 홈의 최근 목적지
lib/route/      경로 목록 화면과 정렬, 상세 화면
lib/settings/   설정값 저장, 설정 화면, 안내 목소리 고르기 화면
lib/theme/      여러 화면이 같이 쓰는 색, 글자 모양, 아이콘 코드
assets/fonts/   글꼴 SUIT(OFL-1.1)와 Tabler Icons(MIT), 라이선스 원문
assets/voices/  앱에 담은 안내 목소리의 이름과 만드는 값
tool/           음성 모델과 목소리 파일을 만드는 스크립트
test/           lib 와 같은 폴더로 나눈 모델, 화면, 안내 회귀 테스트
test/support/   여러 테스트가 쓰는 대역과 픽스처
```

폴더는 도메인으로 나누고, 그 도메인의 화면과 위젯도 같은 폴더에 둡니다.

아이콘을 더 쓰려면 [Tabler Icons](https://tabler.io/icons)에서 고른 글자 코드를 `lib/theme/app_icons.dart`에 `const`로 추가합니다. release 빌드는 여기 적힌 글자만 글꼴에 남깁니다.

## 화면

| 화면 | 그림 |
|---|---|
| 홈 | `docs/app/44-home-map.png` |
| 경로 목록 | `docs/app/45-route-list.png` |
| 이동 수단 고르기 | `docs/app/50-segment-modes.png` |
| 경유지와 구간 수단을 정한 목록 | `docs/app/46-route-list-via.png` |
| 경로 상세 | `docs/app/47-route-detail.png` |
| 안내 | `docs/app/48-guide.png` |
| 안내 중인 홈 | `docs/app/49-home-guiding.png` |

## 실행 검증

1. 설정 화면에서 `/health`, `/users/me`, `/users/me/speed` 연결 확인
2. 장소를 검색하고 경로 목록에서 지도 상세로 진입
3. 안내 시작 후 위치, 알림, 활동 권한 확인
4. 오버레이를 켠 경우 홈으로 이동해 미니 지도 표시, 터치 통과, 앱 복귀 시 숨김 확인
5. 화면을 끄거나 홈으로 이동한 뒤에도 샘플 업로드 확인
6. 안내 종료 후 남은 샘플 전송과 속도 프로파일 확인. 비행기 모드로 시작하고 끝낸 안내는 연결한 뒤 앱을 다시 열면 전송되는지 확인
7. 경로 상세에서 출발 알림을 걸고, 홈의 표시와 시각에 맞춰 오는 알림, 알림을 눌렀을 때 열리는 경로 확인
8. `flutter run`과 `adb logcat -s flutter:E AndroidRuntime:E`에서 예외 확인

에뮬레이터 위치는 `adb emu geo fix <longitude> <latitude>`로 주입할 수 있습니다.

앱은 로컬 사용을 위해 평문 HTTP와 debug key release 서명을 사용합니다. 공개 배포 전 TLS, network security, release signing 설정이 필요합니다.
