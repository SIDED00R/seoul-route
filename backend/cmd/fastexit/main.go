// fastexit: 빠른하차정보와 에스컬레이터 설치현황 전체를 받아 서버가 기동할 때 읽는 JSON 파일로 저장한다(docs/fast-exit.md).
//
//	cd backend && go run ./cmd/fastexit
//
// DATA_GO_KR_KEY 는 포털에서 「서울교통공사_빠른하차정보」 활용신청이 승인돼 있어야 한다. 에스컬레이터 현황은 SEOUL_OPENAPI_KEY 로 받는다. 키·URL 은 출력하지 않는다.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/config"
	"github.com/SIDED00R/seoul-route/backend/internal/fastexit"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}

func run() error {
	settings, err := config.Load()
	if err != nil {
		return err
	}
	key := settings.BusArrivalKey
	if key == "" {
		return fmt.Errorf("DATA_GO_KR_KEY 가 없다")
	}
	if decoded, err := url.QueryUnescape(key); err == nil { // 포털이 주는 키는 URL 인코딩된 형태
		key = decoded
	}
	rows, err := fastexit.Fetch(&http.Client{Timeout: 60 * time.Second}, fastexit.APIURL, key)
	if err != nil {
		return err
	}
	if err := writeJSON(settings.FastExitJSON, rows); err != nil {
		return err
	}
	fmt.Printf("빠른하차 %d행 → %s\n", len(rows), settings.FastExitJSON)
	if settings.SeoulOpenAPIKey == "" {
		fmt.Println("경고: SEOUL_OPENAPI_KEY 없음 — 에스컬레이터 운행방향은 받지 못했다(계단만 표시된다)")
		return nil
	}
	escalators, err := fastexit.FetchEscalators(&http.Client{Timeout: 60 * time.Second},
		fastexit.EscalatorAPIURL, settings.SeoulOpenAPIKey)
	if err != nil {
		return err
	}
	// 정적 설비 대장이라 0행은 정상 결과가 아니다.
	if len(escalators) == 0 {
		return fmt.Errorf("에스컬레이터 0행 — 기존 %s 를 그대로 둔다", settings.EscalatorJSON)
	}
	if err := writeJSON(settings.EscalatorJSON, escalators); err != nil {
		return err
	}
	fmt.Printf("에스컬레이터 %d행 → %s\n", len(escalators), settings.EscalatorJSON)
	return nil
}

func writeJSON(path string, rows []json.RawMessage) error {
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
