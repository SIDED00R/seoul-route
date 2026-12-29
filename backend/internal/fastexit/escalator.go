package fastexit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// EscalatorAPIURL 은 서울 열린데이터광장 「서울교통공사_에스컬레이터 설치현황」. 인증키는 SEOUL_OPENAPI_KEY 를 쓴다.
const EscalatorAPIURL = "http://openapi.seoul.go.kr:8088"

// escalatorService 는 그 데이터셋의 서비스명.
const escalatorService = "tbTrfcEscalInstlPrst"

// escalatorRow 는 승강기번호로 빠른하차 자료와 연결되는 에스컬레이터다.
type escalatorRow struct {
	Number    string `json:"ESCAL_NO"`
	Direction string `json:"DIRECTION"`  // 상행·하행·상/하겸용
	Position  string `json:"INSTL_PSTN"` // 설치위치 "1번 출입구", "환승통로(1,3호선)"
}

// goesUp 은 승강장에서 위로 올라가는 에스컬레이터인지. 내릴 때 쓸모가 있는 건 이쪽뿐이다.
func (e escalatorRow) goesUp() bool { return e.Direction != "하행" }

// transfer 는 이 에스컬레이터가 환승 통로로 이어지는지.
func (e escalatorRow) transfer() bool { return strings.Contains(e.Position, "환승") }

// loadEscalators 는 cmd/fastexit 이 저장한 JSON(행 배열)을 승강기번호 → 에스컬레이터로 읽는다.
func loadEscalators(path string) (map[string]escalatorRow, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []escalatorRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]escalatorRow, len(rows))
	for _, escalator := range rows {
		if number := strings.TrimSpace(escalator.Number); number != "" {
			out[number] = escalator
		}
	}
	return out, nil
}

// FetchEscalators 는 에스컬레이터 설치현황 전체를 API 응답 그대로 모아 돌려준다. 열린데이터광장은 1콜 1,000행이다.
// 키는 URL 경로에 들어가므로 오류에 URL 을 싣지 않는다.
func FetchEscalators(httpClient *http.Client, base, key string) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for start := 1; ; start += pageSize {
		rows, last, err := fetchEscalatorPage(httpClient, base, key, start)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if last {
			return out, nil
		}
	}
}

// escalatorPage 는 에스컬레이터 API 응답 봉투다. 오류는 HTTP 200 으로 오고 봉투가 세 가지다: 서비스 래퍼 안(RESULT),
// 래퍼 없는 최상위 RESULT, 평면 CODE.
type escalatorPage struct {
	Result struct {
		Code    string `json:"CODE"`
		Message string `json:"MESSAGE"`
	} `json:"RESULT"`
	Code    string `json:"CODE"`
	Message string `json:"MESSAGE"`
	Body    struct {
		Result struct {
			Code    string `json:"CODE"`
			Message string `json:"MESSAGE"`
		} `json:"RESULT"`
		Row []json.RawMessage `json:"row"`
	} `json:"tbTrfcEscalInstlPrst"`
}

// fetchEscalatorPage 는 start 행부터 한 페이지를 받는다. last 는 더 받을 행이 없다는 뜻이다.
func fetchEscalatorPage(
	httpClient *http.Client,
	base, key string,
	start int,
) (rows []json.RawMessage, last bool, err error) {
	endpoint := fmt.Sprintf("%s/%s/json/%s/%d/%d/", base, url.PathEscape(key), escalatorService, start, start+pageSize-1)
	response, err := httpClient.Get(endpoint)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, false, fmt.Errorf("에스컬레이터 API %d행부터: %w", start, err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		return nil, false, fmt.Errorf("에스컬레이터 API %d행부터: %w", start, err)
	}
	// 잘못된 키는 /json/ 요청에도 XML 로 오므로 이 Unmarshal 이 막는다.
	var page escalatorPage
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, false, fmt.Errorf("에스컬레이터 API %d행부터: HTTP %d, 응답 해석 실패: %w: %.120s",
			start, response.StatusCode, err, body)
	}
	for _, result := range [...]struct{ code, message string }{
		{page.Result.Code, page.Result.Message}, {page.Code, page.Message}, {page.Body.Result.Code, page.Body.Result.Message},
	} {
		switch result.code {
		case "", "INFO-000":
		case "INFO-200": // 범위 밖 = 빈 페이지. 받은 행 없이 끝낸다(전체가 1,000의 배수일 때 온다)
			return nil, true, nil
		default:
			return nil, false, fmt.Errorf("에스컬레이터 API %d행부터: %s %s", start, result.code, result.message)
		}
	}
	return page.Body.Row, len(page.Body.Row) < pageSize, nil
}
