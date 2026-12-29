// Package config 는 환경변수와 레포 루트 .env 에서 설정을 읽는다. 환경변수가 .env 보다 우선한다.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Port                string
	DatabaseURL         string
	OTPURL              string
	JWTSecret           string
	GoogleOAuthClientID string // 비어 있으면 /auth/google 이 503 을 돌려준다
	AuthAllowedEmails   string // 쉼표 구분 허용 계정 이메일. 비어 있으면 모든 Google 계정 허용(auth.EmailAllowlist)
	SeoulOpenAPIKey     string // 비어 있으면 따릉이 GBFS 어댑터를 띄우지 않는다
	PublicURL           string // OTP 가 GBFS 를 읽어갈 이 서버의 주소
	KakaoRESTKey        string // 비어 있으면 /places/search·/places/reverse·/places/landmark 가 503. 키는 서버에만 두고 앱에는 내려보내지 않는다
	VWorldKey           string // 비어 있으면 /tiles/* 가 503, /places/reverse 는 VWorld 건물 이름 없이 답한다
	BusArrivalKey       string // 공공데이터포털 키(DATA_GO_KR_KEY). 비면 버스 첫 탑승 실시간 보정 없음
	SubwayRealtimeKey   string // 열린데이터광장 지하철 실시간 키. 비면 지하철 첫 탑승 실시간 보정 없음
	GTFSZip             string // 생성 GTFS zip(배차간격과 노선 색). 기본 <레포>/otp/data/seoul-gtfs.zip, 없으면 둘 다 표시 없음
	CrossingsCSV        string // 횡단보도 좌표(otp/extract_crossings.py). 기본 <레포>/otp/data/crossings.csv, 없으면 안내·대기 미반영
	FastExitJSON        string // 빠른하차 자료(cmd/fastexit). 기본 <레포>/otp/data/fast-exit.json, 없으면 하차 칸 표시 없음
	EscalatorJSON       string // 에스컬레이터 운행방향(cmd/fastexit). 기본 <레포>/otp/data/escalator.json, 없으면 계단만
	RailPatternsJSON    string // 열차 정차 순서와 승강장 번호(otp/rail_patterns.py). 기본 <레포>/otp/data/rail-patterns.json, 없으면 승강장 번호 없음
	FastTransferJSON    string // 빠른 환승 자료(otp/fetch_fast_transfers.py). 기본 <레포>/otp/data/fast-transfer.json, 없으면 빠른하차 자료의 환승통로만
	RailWaysCSV         string // 도시철도 선로(otp/extract_rail.py). 기본 <레포>/otp/data/rail-ways.csv, 없으면 지상 열차 판정 없음
	ShopsCSV            string // 상가(otp/fetch_shop_places.py). 기본 <레포>/otp/data/shop-places-seoul.csv, 없으면 부분 일치 없음
	PopularPlacesCSV    string // 알려진 장소 이름(otp/extract_popular_places.py). 기본 <레포>/otp/data/popular-places.csv, 없으면 완성 없음
	ODsayKey            string // ODsay Lab 키. cmd/odcompare(정확도 대조)에서만 쓴다. 서버는 안 쓴다
}

// Load 는 .env(있으면)를 읽고 환경변수로 덮어쓴 뒤 필수값을 검사한다.
func Load() (Config, error) {
	values, defaultGTFS, err := readRepositoryEnvironment()
	if err != nil {
		return Config{}, err
	}
	get := func(key, fallback string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		if value := values[key]; value != "" {
			return value
		}
		return fallback
	}
	config := Config{
		Port:                get("PORT", "8081"),
		DatabaseURL:         get("DATABASE_URL", ""),
		OTPURL:              strings.TrimRight(get("OTP_URL", "http://localhost:8080"), "/"),
		JWTSecret:           get("JWT_SECRET", ""),
		GoogleOAuthClientID: get("GOOGLE_OAUTH_CLIENT_ID", ""),
		AuthAllowedEmails:   get("AUTH_ALLOWED_EMAILS", ""),
		SeoulOpenAPIKey:     get("SEOUL_OPENAPI_KEY", ""),
		KakaoRESTKey:        get("KAKAO_REST_API_KEY", ""),
		VWorldKey:           get("VWORLD_API_KEY", ""),
		BusArrivalKey:       decodePortalKey(get("DATA_GO_KR_KEY", "")),
		SubwayRealtimeKey:   get("SEOUL_SUBWAY_REALTIME_KEY", ""),
		GTFSZip:             get("GTFS_ZIP", defaultGTFS),
		CrossingsCSV:        get("CROSSINGS_CSV", filepath.Join(filepath.Dir(defaultGTFS), "crossings.csv")),
		FastExitJSON:        get("FAST_EXIT_JSON", filepath.Join(filepath.Dir(defaultGTFS), "fast-exit.json")),
		EscalatorJSON:       get("ESCALATOR_JSON", filepath.Join(filepath.Dir(defaultGTFS), "escalator.json")),
		RailPatternsJSON:    get("RAIL_PATTERNS_JSON", filepath.Join(filepath.Dir(defaultGTFS), "rail-patterns.json")),
		FastTransferJSON:    get("FAST_TRANSFER_JSON", filepath.Join(filepath.Dir(defaultGTFS), "fast-transfer.json")),
		RailWaysCSV:         get("RAIL_WAYS_CSV", filepath.Join(filepath.Dir(defaultGTFS), "rail-ways.csv")),
		ShopsCSV:            get("SHOPS_CSV", filepath.Join(filepath.Dir(defaultGTFS), "shop-places-seoul.csv")),
		PopularPlacesCSV:    get("POPULAR_PLACES_CSV", filepath.Join(filepath.Dir(defaultGTFS), "popular-places.csv")),
		ODsayKey:            get("ODSAY_API_KEY", ""),
	}
	config.PublicURL = strings.TrimRight(get("PUBLIC_URL", "http://localhost:"+config.Port), "/")
	return config, config.validate()
}

// decodePortalKey 는 공공데이터포털 키를 푼다. 포털은 URL 인코딩된 키와 풀린 키를 함께 주고, 풀린 키의 + 는 공백이 아니라 글자
// 그대로다.
func decodePortalKey(key string) string {
	decoded, err := url.PathUnescape(key)
	if err != nil {
		return key // 풀린 키다
	}
	return decoded
}

func (c Config) validate() error {
	var missing []string
	if c.DatabaseURL == "" {
		missing = append(missing, "DATABASE_URL")
	}
	if len(c.JWTSecret) < 32 {
		missing = append(missing, "JWT_SECRET(32자 이상)")
	}
	if len(missing) > 0 {
		return fmt.Errorf("설정 누락: %s", strings.Join(missing, ", "))
	}
	return nil
}

// readRepositoryEnvironment 는 레포 루트 .env 의 값과 기본 GTFS zip 경로를 돌려준다. 루트가 없으면 둘 다 비어 있다.
func readRepositoryEnvironment() (values map[string]string, defaultGTFS string, err error) {
	values = map[string]string{}
	root, err := FindRepositoryRoot()
	if err != nil {
		return values, "", nil // 배포 이미지에는 레포가 없어 환경변수만 쓴다
	}
	if err := readEnvironmentFile(filepath.Join(root, ".env"), values); err != nil {
		return nil, "", fmt.Errorf(".env 읽기: %w", err)
	}
	return values, filepath.Join(root, "otp", "data", "seoul-gtfs.zip"), nil
}

// readEnvironmentFile 은 path 의 KEY=값 줄을 into 에 담는다. 파일이 없으면 아무것도 담지 않는다.
func readEnvironmentFile(path string, into map[string]string) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			value = strings.TrimSpace(value)
			if len(value) >= 2 && ((value[0] == '\'' && value[len(value)-1] == '\'') ||
				(value[0] == '"' && value[len(value)-1] == '"')) {
				value = value[1 : len(value)-1]
			}
			into[strings.TrimSpace(key)] = value
		}
	}
	return scanner.Err()
}

// FindRepositoryRoot 는 실행 위치에서 위로 올라가며 공개 설정 예시(.env.example)가 있는 저장소 루트를 찾는다.
func FindRepositoryRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, ".env.example")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("레포 루트 없음")
		}
		directory = parent
	}
}
