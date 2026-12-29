package fastexit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// APIURL 은 공공데이터포털 「서울교통공사_빠른하차정보」 조회 주소.
const APIURL = "https://apis.data.go.kr/B553766/inout/getFstExit"

// pageSize 는 API 한 번에 받을 행 수다.
const pageSize = 1000

type apiPage struct {
	Response struct {
		Header struct {
			Code    string `json:"resultCode"`
			Message string `json:"resultMsg"`
		} `json:"header"`
		Body struct {
			Items struct {
				Item []json.RawMessage `json:"item"`
			} `json:"items"`
			Total int `json:"totalCount"`
		} `json:"body"`
	} `json:"response"`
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

// Fetch 는 전체 행을 API 응답 그대로 모아 돌려준다. 키는 요청 URL 에만 들어가므로 오류에는 URL 을 싣지 않는다.
func Fetch(httpClient *http.Client, base, key string) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for pageNo := 1; ; pageNo++ {
		query := url.Values{"serviceKey": {key}, "dataType": {"JSON"}, "pageNo": {strconv.Itoa(pageNo)},
			"numOfRows": {strconv.Itoa(pageSize)}}
		response, err := httpClient.Get(base + "?" + query.Encode())
		if err != nil {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				err = urlErr.Err
			}
			return nil, fmt.Errorf("빠른하차 API %d쪽: %w", pageNo, err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("빠른하차 API %d쪽: %w", pageNo, err)
		}
		var page apiPage
		if err := json.Unmarshal(body, &page); err != nil { // 키 오류·한도 초과는 XML 로 온다
			return nil, fmt.Errorf("빠른하차 API %d쪽: HTTP %d, 응답 해석 실패: %w: %.120s",
				pageNo, response.StatusCode, err, body)
		}
		if page.Response.Header.Code != "00" {
			return nil, fmt.Errorf("빠른하차 API %d쪽: %s %s", pageNo, page.Response.Header.Code, page.Response.Header.Message)
		}
		out = append(out, page.Response.Body.Items.Item...)
		if len(out) == 0 { // 정적 자료라 0행은 정상 결과가 아니다
			return nil, errors.New("빠른하차 API: 0행")
		}
		if len(page.Response.Body.Items.Item) == 0 || len(out) >= page.Response.Body.Total {
			return out, nil
		}
	}
}
