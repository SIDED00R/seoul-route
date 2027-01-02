# seoul-route

서울, 경기도, 인천에서 지하철과 버스, 도보를, 서울에서는 따릉이까지 조합하는 Android 길찾기입니다. Flutter 앱이 Go API를 호출하고, API가 OpenTripPlanner(OTP)의 후보에 실시간 첫 탑승 정보, 횡단보도 대기, 사용자별 이동 속도를 반영합니다.

https://github.com/user-attachments/assets/4305a293-c67a-4db2-b571-4aa72df5474c

정부서울청사에서 코엑스까지 가는 경로를 골라 안내를 시작하고 첫 역까지 걷는 과정입니다. 에뮬레이터에 위치를 넣어 찍었고, 걷는 구간은 8배속입니다.

```powershell
docker compose --env-file .env.dev -f deploy/compose.dev.yml up -d   # 서버: PostgreSQL, OTP, API
Set-Location app; flutter run --flavor dev                            # 앱
```

개인용 로컬 실행을 전제로 하며 공개 배포 환경은 제공하지 않습니다. 서버를 띄우기 전에 아래 [설정](#설정)과 [데이터 준비](#데이터-준비)가 필요합니다.

## 구성

```text
app/       Flutter Android 앱
backend/   인증, 경로 보정, 외부 API 프록시, 궤적과 속도 학습
gtfs/      서울, 경기, 인천 버스와 도시철도 데이터를 합치는 GTFS 생성기
otp/       OTP 설정과 데이터 전처리 스크립트
deploy/    PostgreSQL, OTP, API Docker Compose와 배포 스크립트
docs/      모델 근거, 운영 절차, 정확도 평가
```

앱과 OTP는 API를 통해서만 통신합니다. 카카오 REST, VWorld 같은 외부 API 키는 앱에 넣지 않습니다. 앱에 들어가는 외부 키는 지도를 그리는 카카오 네이티브 앱 키 하나이고, 이 키는 등록한 패키지와 서명의 앱에서만 동작합니다([앱 README](app/README.md#카카오-지도)).

## 주요 기능

- 대중교통, 따릉이, 도보 경로. 경유지는 최대 5개이고 경유지마다 체류 시간을 줄 수 있으며, 구간마다 수단을 대중교통, 지하철, 버스, 따릉이, 도보 중에서 고정할 수 있습니다.
- 결과 목록은 최소 시간, 최소 환승, 최소 도보 여정만 이름표를 붙여 표시([고르는 기준](docs/routing-accuracy.md#목록에-고르는-여정))
- 지금 출발, 출발 시각, 도착 시각 지정. 도착 시각 지정은 경유지와 구간 수단 고정 없이만 됩니다.
- 나갈 시각 5분 전 알림. 한 번에 하나만 걸 수 있고, 건 뒤의 지연이나 실시간 도착은 반영하지 않습니다.
- 자주 가는 곳에서 건물을 나오고 들어가는 시간을 폰이 스스로 재서 소요 시간에 포함
- 출발지 현재 위치 자동 채움, 출발지와 도착지 바꾸기
- 결과 목록에 출발 시각과 도착 시각, 상세에 구간별 시각과 대중교통 방면, 정거장 수
- 따릉이 이용권(1시간권, 2시간권) 한도를 넘는 대여는 중간 대여소에 반납하고 다시 빌리는 경로로 탐색
- 결과 목록은 빠른 순이고, 전환하면 출발 대기와 환승, 대여 비용을 포함한 추천 순
- 서울과 경기도 버스, 지하철 첫 탑승의 실시간 도착 보정
- 버스 배차, 지하철 앞뒤 열차, 따릉이 잔여 대수 표시
- 타는 지하철 노선의 지연, 무정차 통과 공지 표시(서울교통공사가 알리는 노선). 공지는 소요 시간에 반영하지 않습니다.
- 도보 안내의 횡단보도 표시, 신호 횡단보도 기대 대기와, 대기로 차를 놓칠 때 일찍 출발하거나 재탐색
- 위치와 활동 샘플로 배우는 개인 걷기 속도와 자전거 속도
- 화면을 벗어나도 유지되는 안내 세션과 Android 위치 포그라운드 서비스
- 안내 중 도보 경로를 벗어나면 재탐색. 지하철에서 다른 역에 내려 걷거나 다른 열차를 타면 그 상태에 맞춰 남은 여정을 재탐색
- Google 로그인 또는 개발용 JWT 인증

## 요구 환경

| 구성 요소 | 버전 |
|---|---|
| OTP | 2.10.0 |
| Java | 25 |
| Go | 1.27 |
| Python | 3.13 |
| PostgreSQL | 17, Compose는 PostGIS 3.5 포함 |
| Flutter | 3.47.4 stable |
| Android | API 36, Android 전용 |

OTP 데이터와 그래프는 Git에 포함하지 않습니다. 그래프 빌드에는 약 8GB, 서빙에는 약 5GB의 Java heap 설정을 사용합니다. 서빙할 때 `-XX:+UseCompactObjectHeaders`를 켜서 5GB에 맞춥니다.

## 설정

```powershell
Copy-Item .env.example .env
```

최소 `DATABASE_URL`과 32자 이상의 `JWT_SECRET`이 필요합니다. 선택 기능은 다음 키를 사용합니다.

| 변수 | 기능 |
|---|---|
| `SEOUL_OPENAPI_KEY` | 따릉이 GBFS, 지하철 공지, 에스컬레이터 방향 수집, 횡단보도 위치 수집 |
| `DATA_GO_KR_KEY` | 서울 버스 데이터, 서울과 경기도 버스 실시간 도착, 빠른하차 정보 수집 |
| `SEOUL_SUBWAY_REALTIME_KEY` | 지하철 실시간 도착 |
| `KRIC_API_KEY` | 코레일과 민자 노선 시간표 |
| `KAKAO_REST_API_KEY` | 장소 검색과 역지오코딩 |
| `VWORLD_API_KEY` | 미니 지도와 카카오 지도를 쓸 수 없을 때의 지도 타일, 건물 이름 |
| `GOOGLE_OAUTH_CLIENT_ID` | Google 로그인 |
| `AUTH_ALLOWED_EMAILS` | Google 로그인 허용 계정(쉼표 구분). 비우면 전부 허용, 목록 밖은 403 |
| `ODSAY_API_KEY` | 경로 정확도 대조 |
| `TMAP_APP_KEY` | 도보 우회 대조(`otp/walk_audit/walk_detour_scan.py`를 실행할 때만 씀) |

값에 `$`가 있으면 Compose 보간을 막도록 작은따옴표로 감쌉니다. `.env`, API 키, OTP jar, 원천 데이터와 생성물은 커밋하지 않습니다.

## 데이터 준비

아래 세 가지를 먼저 받아 둡니다.

- OTP: [GitHub 릴리스 v2.10.0](https://github.com/opentripplanner/OpenTripPlanner/releases/tag/v2.10.0)의 `otp-shaded-2.10.0.jar`를 `otp/`에 둡니다.
- OSM: Geofabrik의 [south-korea-latest.osm.pbf](https://download.geofabrik.de/asia/south-korea-latest.osm.pbf)를 `otp/data/`에 둡니다.
- 국가교통DB GTFS 파일럿: [국가교통DB](https://ktdb.go.kr)에 로그인해 "정보공개 > 자료신청 > 교통분석자료 신청 > 교통망 GIS DB > 대중교통"에서 "대중교통 GTFS(2025-03)"를 신청하고, 받은 zip을 `otp/data/202503_GTFS_DataSet/`에 풉니다.

나머지 데이터는 루트에서 다음 순서로 만듭니다.

```powershell
pip install osmium openpyxl certifi pytest   # OSM 전처리, 인천 버스 노선현황 엑셀, 레일포털 접속, otp 테스트용
Set-Location otp
python -m osm.extract_seoul
python -m osm.patch_osm           # otp/osm/osm-overrides.json 적용(낡은 OSM 태그, 끊긴 길, 출입구 번호 보정). 추출 뒤 매번
python -m osm.extract_entrances
python -m osm.extract_stations    # 출입구 통로 거리를 잴 승강장 중심(OSM 역 노드)
python -m osm.fetch_seoul_crosswalks   # 서울시 횡단보도. 아래 extract_crossings 가 OSM 과 합친다
python -m osm.fetch_local_crosswalks   # 경기도와 인천의 시군구가 낸 횡단보도
python -m osm.extract_crossings
python -m osm.split_sidewalks     # 큰길을 양쪽 보행선으로 나눈 그래프 빌드용 OSM
python -m osm.extract_rail
python -m rail.fetch_metro_timetable
python -m rail.fetch_kric_timetable
python -m bus.fetch_gyeonggi_buses   # 경기도 버스 노선(날마다 갱신)
python -m bus.fetch_incheon_buses    # 인천 버스 노선
python -m places.fetch_shop_places   # 장소 검색 부분 일치용 상가(분기 갱신, 없으면 카카오 결과만)
python -m places.extract_popular_places   # 입력 중인 장소 이름 완성용. OSM 과 상가 목록에서 뽑는다

Set-Location ../gtfs
go run ./cmd/gtfsgen fetch
go run ./cmd/gtfsgen build
Copy-Item out/seoul-gtfs.zip ../otp/data/seoul-gtfs.zip

Set-Location ../backend
go run ./cmd/fastexit             # 지하철 빠른 하차와 에스컬레이터(없으면 하차 칸 표시만 빠짐)

Set-Location ../otp
python -m rail.rail_patterns       # 열차 정차 순서와 승강장 번호. 위의 GTFS 와 OSM 을 읽는다
python -m rail.fetch_fast_transfers   # 빠른 환승(없으면 갈아탈 때의 칸 표시가 1~8호선 일부에만 나옴)
Set-Location ..
```

원천 파일과 폴백 규칙은 [GTFS 생성기](docs/gtfs-generator.md)에 정리되어 있습니다.

OTP 그래프를 빌드하고 실행합니다.

```powershell
Set-Location otp
java -Xmx8G -jar otp-shaded-2.10.0.jar --build --save .
java -Xmx5G -XX:+UseCompactObjectHeaders -jar otp-shaded-2.10.0.jar --load .
```

`Transit built. |Stops|=` 값이 0이면 GTFS가 빠진 그래프입니다.

## 실행

백엔드만 띄울 때는 PostgreSQL을 준비한 뒤 실행합니다.

```powershell
Set-Location ../backend
go run ./cmd/api
go run ./cmd/devtoken local-user  # Google 로그인 전 개발 토큰
```

전체 서버 스택은 루트에서 Compose로 띄웁니다. 운영과 개발은 프로젝트명, DB 볼륨, 포트, 환경 파일이 다른 두 스택으로 나란히 돕니다.

```powershell
docker compose --env-file .env -f deploy/compose.yml up -d           # 운영
docker compose --env-file .env.dev -f deploy/compose.dev.yml up -d   # 개발
```

| | 운영 | 개발 |
|---|---|---|
| 파일 | `deploy/compose.yml` + `.env` | `deploy/compose.dev.yml` + `.env.dev` |
| API / OTP / DB 포트 | 8081 / 8080 / 내부만 | 8082 / 8083 / 5433 |
| 붙는 앱 | prod flavor | dev flavor |
| `AUTH_ALLOWED_EMAILS` | 실제 개인 계정만 | 테스트 계정만 |
| `JWT_SECRET` | 개발과 다른 값 | 운영과 다른 값(운영 토큰이 개발에서 안 통한다) |

`.env.dev`는 `.env.example`을 한 번 더 복사해 만듭니다. 그래프와 `otp/data/`는 두 스택이 같은 `otp/`를 읽기 전용으로 공유하고, 개발 스택은 `OTP_DIR`로 다른 경로를 줄 수 있습니다. Compose 실행 전 `otp/graph.obj`와 `otp/data/` 생성물이 필요합니다. 모든 포트는 loopback에만 바인딩됩니다.

앱 실행 방법과 Google OAuth 설정은 [앱 README](app/README.md)를 따릅니다.

## 배포와 운영

배포는 스크립트로 합니다. 현재 체크아웃이 깨끗한지 확인하고, 그 커밋을 이미지에 넣어 올린 뒤(`GIT_SHA`가 `/health`의 `version`으로 나갑니다), 실제 경로를 호출하는 스모크가 통과해야 끝납니다.

```powershell
.\deploy\release.ps1 prod    # 운영: 공개 경로와 보호 경로(401) 스모크
.\deploy\release.ps1 dev     # 개발: devtoken 으로 경로 탐색까지 스모크
bash deploy/smoke.sh http://localhost:8081            # 스모크만 다시 돌릴 때
```

스모크는 보호 경로가 404이면 실패합니다. 그 빌드에 API가 없다는 뜻입니다. `version`이 체크아웃 커밋과 다르면 다른 트리에서 빌드한 이미지입니다.

운영 DB는 `.\deploy\backup_db.ps1`이 `%USERPROFILE%\seoul-route-db-backup`에 최근 14개를 남깁니다. `-Register`로 작업 스케줄러에 등록하면 로그인 5분 뒤와 매일 21:00에 돕니다. `release.ps1 prod`도 배포 직전에 한 번 뜹니다. 복구 절차는 [DB 백업과 복구](docs/db-backup.md)에 있습니다.

경로 데이터(OSM, 지하철 시간표, 버스 노선, 빠른 하차와 환승, 상가 목록)는 `deploy/refresh/refresh_data.py`가 매달 1일 다시 받습니다. 버스 노선은 하루 한도 때문에 28일과 나눠 받습니다. 받은 데이터로 GTFS와 그래프를 만들고, 개발 OTP에서 새로 받은 ODsay 결과와 대조해 이전 데이터보다 나빠지지 않았으면 운영에 반영합니다. 실패하거나 PC가 꺼져 중간에 끊기면 되돌립니다. 출구 번호는 카카오 장소와 대조하고, 역 이름은 실시간 도착 API, OSM과 대조합니다. 실패나 경고가 있으면 Windows 알림이 뜹니다. 등록 방법과 기준은 [경로 데이터 갱신](docs/data-refresh.md)에 있습니다.

## API

| 경로 | 인증 | 설명 |
|---|---:|---|
| `GET /health` | 아니요 | DB와 OTP 상태 |
| `GET /auth/config` | 아니요 | Google 웹 client ID |
| `POST /auth/google` | 아니요 | Google ID token을 서버 JWT로 교환 |
| `GET /gbfs/*.json` | 아니요 | OTP용 따릉이 GBFS |
| `POST /routes/plan` | 예 | 경로 탐색 |
| `GET`, `POST`, `DELETE /routes/recent` | 예 | 최근 목적지 조회, 저장, 모두 삭제 |
| `GET /places/search`, `/places/reverse`, `/places/landmark` | 예 | 장소 검색, 역지오코딩, 회전점 랜드마크 |
| `GET /subway/arrivals` | 예 | 탈 수 있는 다음 열차의 도착 시간 |
| `GET /bus/arrivals` | 예 | 정류장에 올 다음 버스의 도착 시간 |
| `GET /subway/ground-pressure` | 예 | 가까운 지하철역 지상의 지금 기압 |
| `GET /subway/nearest-station` | 예 | 가까운 지하철역과 승강장 깊이 |
| `POST /subway/surface-track` | 예 | 좌표들이 모두 지상 선로 위인지 |
| `GET /tiles/{z}/{x}/{y}.png` | 예 | 지도 타일 |
| `GET`, `DELETE /users/me` | 예 | 내 계정 조회와 탈퇴 |
| `GET`, `POST /users/me/favorites` | 예 | 자주 가는 곳 조회와 추가 |
| `PUT`, `DELETE /users/me/favorites/{id}` | 예 | 자주 가는 곳 수정과 삭제 |
| `POST /trips`, `/trips/{id}/traces`, `/trips/{id}/end` | 예 | 안내 궤적과 속도 학습 |
| `GET /users/me/speed` | 예 | 개인 속도 |

## 검증

```powershell
Set-Location gtfs
go vet ./...
go test ./...

Set-Location ../backend
docker exec seoul-route-dev-postgres-1 psql -U seoul -d seoul_route -c "CREATE DATABASE seoul_route_test"   # 처음 한 번만
$env:TEST_DATABASE_URL='postgres://seoul:seoul@localhost:5433/seoul_route_test?sslmode=disable'
go vet ./...
go test ./...

Set-Location ../otp
python -m pytest

Set-Location ../deploy/refresh
python -m pytest

Set-Location ../../app
flutter analyze
flutter test
```

백엔드 DB 통합 테스트는 개발 스택 DB의 `seoul_route_test`를 쓰고, `TEST_DATABASE_URL`이 없으면 건너뛰므로 완전한 검증이 아닙니다. 서버 변경은 `/health`, 미인증 요청, 정상 경로, 잘못된 좌표 요청의 실제 응답도 확인합니다. 앱 변경은 검색, 결과, 상세, 안내, 종료로 이어지는 흐름과 콘솔 오류를 에뮬레이터나 실기기에서 확인합니다.

## 제한과 보안

- 버스 GTFS는 평균 배차와 구간 속도에 기반한 근사값입니다.
- 일부 도시철도 노선은 원천 시간표가 없어 파일럿 데이터가 남아 있습니다.
- 원본 위치 궤적은 30일 후 삭제하고, 탈퇴하면 trip, 속도 프로파일과 함께 삭제합니다.
- 앱 JWT는 Android Keystore 기반 저장소에 보관합니다.
- 서버 JWT는 30일 동안 유효합니다. 남은 기간이 7일 이하인 토큰으로 요청하면 서버가 응답의 `Renewed-Token` 헤더로 새 토큰을 주고, 앱은 저장한 토큰을 그 토큰으로 바꿉니다.
- `AUTH_ALLOWED_EMAILS`에서 뺀 계정도 이미 받은 JWT로는 계속 접속합니다. 끊으려면 그 사용자의 `users.deleted_at`에 시각을 넣습니다. 다시 로그인할 수도 없게 됩니다. 이메일은 저장하지 않으므로 사용자 행은 Google 계정 번호(`users.google_sub`)로만 찾을 수 있습니다.
- `JWT_SECRET`을 바꾸면 모든 사용자가 로그아웃됩니다.
- 로컬 개발용 평문 HTTP가 허용되어 있으므로 공개 배포 전 TLS와 Android network security 설정이 필요합니다.

## 문서

- [경로 데이터 갱신](docs/data-refresh.md)
- [DB 백업과 복구](docs/db-backup.md)
- [GTFS 생성](docs/gtfs-generator.md)
- [경로 정확도 평가](docs/routing-accuracy.md)
- [도보 OSM 결함 점검](docs/walk-audit.md)
- [자전거 라우팅](docs/bicycle-routing.md)
- [횡단보도 대기](docs/crossing-wait.md)
- [경유지 체류와 따릉이 대여 한도](docs/via-stay-bike-limit.md)
- [건물을 나오고 들어가는 시간](docs/building-time.md)
- [장소 검색 순서](docs/place-search.md)
- [안내와 경로 이탈](docs/guide-navigation.md)
- [속도 학습](docs/speed-learning.md)
- [빠른 하차와 빠른 환승](docs/fast-exit.md)
- [OTP와 외부 API 제약](docs/external-api-limits.md)

## 라이선스

작성한 소스 코드는 [MIT License](LICENSE)를 따릅니다. 지도와 교통 데이터, 스크린샷의 권리는 각 제공자에게 있습니다. 날씨 기압은 [Open-Meteo](https://open-meteo.com) 데이터([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/))입니다.
