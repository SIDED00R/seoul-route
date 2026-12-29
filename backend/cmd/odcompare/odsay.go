package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// odsayHTTP 는 ODsay 전용 클라이언트. 응답이 멈추면 그 행만 오류로 남기고 다음 OD 로 넘어가도록 상한을 둔다.
var odsayHTTP = &http.Client{Timeout: 20 * time.Second}

type odsayResponse struct {
	Error  json.RawMessage `json:"error"`
	Result struct {
		Path []struct {
			Info    struct{ TotalTime float64 } `json:"info"`
			SubPath []struct {
				TrafficType int `json:"trafficType"` // 1 지하철 2 버스 3 도보
				Lane        []struct {
					Name      string `json:"name"`
					BusNumber string `json:"busNo"`
				} `json:"lane"`
			} `json:"subPath"`
		} `json:"path"`
	} `json:"result"`
}

// queryODsay 는 searchPubTransPathT 의 1순위 totalTime(분)과 수단열을 돌려준다.
func queryODsay(ctx context.Context, key string, pair od) (float64, string, error) {
	query := url.Values{
		"SX": {fmt.Sprint(pair.OriginLongitude)}, "SY": {fmt.Sprint(pair.OriginLatitude)},
		"EX": {fmt.Sprint(pair.DestinationLongitude)}, "EY": {fmt.Sprint(pair.DestinationLatitude)},
		"apiKey": {key},
	}
	endpoint := "https://api.odsay.com/v1/api/searchPubTransPathT?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, "", err
	}
	response, err := odsayHTTP.Do(request)
	if err != nil {
		return 0, "", fmt.Errorf("요청 실패") // URL 에 키가 있어 원문은 남기지 않는다(타임아웃 오류도 URL 을 담는다)
	}
	defer response.Body.Close()
	var out odsayResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&out); err != nil {
		return 0, "", fmt.Errorf("응답 파싱 실패 (HTTP %d): %w", response.StatusCode, err)
	}
	if len(out.Error) > 0 && string(out.Error) != "null" {
		return 0, "", fmt.Errorf("ODsay 오류 %s", truncate(string(out.Error), 120))
	}
	if len(out.Result.Path) == 0 {
		return 0, "", fmt.Errorf("경로 없음")
	}
	path := out.Result.Path[0]
	var parts []string
	for _, subPath := range path.SubPath {
		if len(subPath.Lane) == 0 {
			continue
		}
		switch subPath.TrafficType {
		case 1:
			parts = append(parts, normalizeLine(subPath.Lane[0].Name))
		case 2:
			parts = append(parts, subPath.Lane[0].BusNumber)
		}
	}
	return path.Info.TotalTime, strings.Join(parts, ">"), nil
}

func truncate(text string, limit int) string {
	if characters := []rune(text); len(characters) > limit {
		return string(characters[:limit])
	}
	return text
}
