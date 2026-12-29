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

// Fetch 는 전체 행을 API 응답 그대로 모아 돌려준다. 키는 요청 URL 에만 들어가므로 오류에는 URL 을 싣지 않는다.
func Fetch(httpClient *http.Client, base, key string) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for pageNumber := 1; ; pageNumber++ {
		query := url.Values{"serviceKey": {key}, "dataType": {"JSON"}, "pageNo": {strconv.Itoa(pageNumber)},
			"numOfRows": {strconv.Itoa(pageSize)}}
		response, err := httpClient.Get(base + "?" + query.Encode())
		if err != nil {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				err = urlErr.Err
			}
			return nil, fmt.Errorf("빠른하차 API %d쪽: %w", pageNumber, err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("빠른하차 API %d쪽: %w", pageNumber, err)
		}
		var page apiPage
		if err := json.Unmarshal(body, &page); err != nil { // 키 오류·한도 초과는 XML 로 온다
			return nil, fmt.Errorf("빠른하차 API %d쪽: HTTP %d, 응답 해석 실패: %w: %.120s",
				pageNumber, response.StatusCode, err, body)
		}
		if header := page.Response.Header; header.Code != "00" {
			return nil, fmt.Errorf("빠른하차 API %d쪽: %s %s", pageNumber, header.Code, header.Message)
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
