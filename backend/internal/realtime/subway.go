package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// subwayIDs: OTP 노선 짧은 이름("4호선", "경의중앙선" 등)에 들어 있는 낱말 → 열린데이터광장 subwayId.
var subwayIDs = []struct{ key, id string }{
	{"인천", ""}, // 인천1호선·인천2호선이 아래 "1호선"·"2호선" 에 걸리지 않게 먼저 둔다
	{"1호선", "1001"}, {"2호선", "1002"}, {"3호선", "1003"}, {"4호선", "1004"}, {"5호선", "1005"},
	{"6호선", "1006"}, {"7호선", "1007"}, {"8호선", "1008"}, {"9호선", "1009"},
	{"경의중앙", "1063"}, {"공항철도", "1065"}, {"경춘", "1067"}, {"수인분당", "1075"}, {"신분당", "1077"},
	{"우이신설", "1092"}, {"서해", "1093"}, {"경강", "1081"}, {"GTX-A", "1032"},
}

var kst = time.FixedZone("KST", 9*3600)

// SubwayClient 는 서울 열린데이터광장 실시간 지하철 도착(realtimeStationArrival) 클라이언트. 역 이름당 1콜.
type SubwayClient struct {
	Key  string
	HTTP *http.Client
	Base string // 기본 http://swopenapi.seoul.go.kr

	mutex sync.Mutex
	cache map[string]subwayEntry // API 역 이름 → 열차 목록
}

type subwayEntry struct {
	at     time.Time
	trains []SubwayTrain
}

// SubwayTrain 은 역에 접근 중인 열차 하나.
type SubwayTrain struct {
	SubwayID   string // "1004" 등(열린데이터광장 노선 코드)
	NextStop   string // trainLineNm "불암산행 - 회현방면" 의 "회현"
	ETASeconds int    // barvlDt 에서 캐시 경과시간을 뺀 값. 음수면 이미 지나감
	Known      bool   // 조회 시점에 ETA 를 믿을 수 있었는지(barvlDt>0 또는 이 역에 도착·진입). 경과 차감과 무관
	// 열차가 어디쯤 있는지. 1호선·신분당선처럼 barvlDt 가 늘 0 인 노선(실측)의 도착 시간을 어림할 때 쓴다.
	Destination string    // 종착역(bstatnNm)
	Location    string    // 지금 있는 역(arvlMsg3)
	Express     bool      // btrainSttus 가 "급행" 등 일반이 아닌 열차
	ReportedAt  time.Time // 위치를 받은 시각(recptnDt). 신분당선은 몇 분 앞선 시각이 온다(실측)
}

// FetchTrains 는 실시간 API 의 역 이름(apiStationName, 예 "천호(풍납토성)")으로 접근 중인 열차 목록을 돌려준다.
// ETASeconds 는 지금 기준(캐시 경과시간 차감, 사본).
func (c *SubwayClient) FetchTrains(ctx context.Context, station string) ([]SubwayTrain, error) {
	c.mutex.Lock()
	entry, ok := c.cache[station]
	c.mutex.Unlock()
	if !ok || time.Since(entry.at) > cacheTTL {
		trains, err := c.fetch(ctx, station)
		if err != nil {
			return nil, err
		}
		entry = subwayEntry{at: time.Now(), trains: trains}
		c.mutex.Lock()
		if c.cache == nil {
			c.cache = map[string]subwayEntry{}
		}
		c.cache[station] = entry
		c.mutex.Unlock()
	}
	ageSeconds := int(time.Since(entry.at).Seconds())
	out := make([]SubwayTrain, len(entry.trains))
	for i, train := range entry.trains {
		train.ETASeconds -= ageSeconds
		out[i] = train
	}
	return out, nil
}

// subwayAPIStatus 는 응답의 결과 코드다. 열차가 있으면 errorMessage 안에, 없거나 실패하면 최상위에 온다(실측).
type subwayAPIStatus struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type subwayArrivalResponse struct {
	subwayAPIStatus
	ErrorMessage subwayAPIStatus `json:"errorMessage"`
	List         []struct {
		SubwayID       string `json:"subwayId"`
		TrainLineName  string `json:"trainLineNm"`
		ArrivalSeconds string `json:"barvlDt"`
		ArrivalCode    string `json:"arvlCd"`
		Message        string `json:"arvlMsg2"`
		Location       string `json:"arvlMsg3"`
		Destination    string `json:"bstatnNm"`
		TrainType      string `json:"btrainSttus"`
		ReportedAt     string `json:"recptnDt"`
	} `json:"realtimeArrivalList"`
}

func (c *SubwayClient) fetch(ctx context.Context, station string) ([]SubwayTrain, error) {
	base := c.Base
	if base == "" {
		base = "http://swopenapi.seoul.go.kr"
	}
	endpoint := fmt.Sprintf("%s/api/subway/%s/json/realtimeStationArrival/0/30/%s", base, c.Key, url.PathEscape(station))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, fmt.Errorf("subway arrival: %w", withoutURL(err))
	}
	defer response.Body.Close()
	var out subwayArrivalResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("subway arrival: 응답 파싱 실패 (HTTP %d): %w", response.StatusCode, err)
	}
	status := out.ErrorMessage
	if status.Code == "" {
		status = out.subwayAPIStatus
	}
	// INFO-200 은 그 역에 오는 열차가 없다는 뜻이다.
	if len(out.List) == 0 && status.Code != "" && status.Code != "INFO-000" && status.Code != "INFO-200" {
		return nil, fmt.Errorf("subway arrival: %s (%s)", status.Message, status.Code)
	}
	trains := make([]SubwayTrain, 0, len(out.List))
	for _, arrival := range out.List {
		etaSeconds, _ := strconv.Atoi(strings.TrimSpace(arrival.ArrivalSeconds)) // 못 읽으면 0, 곧 ETA 를 모르는 열차다
		// 8호선은 몇 역 전 열차에도 도착 코드 1을 준다. 그런 열차는 문구가 "[7]번째 전역 (복정)", "전역 출발" 꼴이다.
		atStation := (arrival.ArrivalCode == "0" || arrival.ArrivalCode == "1") &&
			!strings.Contains(arrival.Message, "전역")
		reportedAt, _ := time.ParseInLocation(time.DateTime, arrival.ReportedAt, kst) // 못 읽으면 zero
		train := SubwayTrain{SubwayID: arrival.SubwayID, NextStop: nextStopOf(arrival.TrainLineName), ETASeconds: etaSeconds,
			Known: etaSeconds > 0 || atStation, Destination: arrival.Destination, Location: arrival.Location,
			Express: arrival.TrainType != "" && arrival.TrainType != "일반", ReportedAt: reportedAt}
		trains = append(trains, train)
	}
	return trains, nil
}

// nextStopOf 는 "불암산행 - 회현방면" → "회현". "(급행) (막차)" 같은 꼬리표는 뗀다.
func nextStopOf(trainLineName string) string {
	_, after, ok := strings.Cut(trainLineName, " - ")
	if !ok {
		return ""
	}
	after = strings.TrimSpace(after)
	if i := strings.Index(after, "방면"); i >= 0 {
		after = after[:i]
	}
	return strings.TrimSpace(after)
}

// subwayIDFor 는 노선 짧은 이름으로 subwayId 를 찾는다. 모르면 "".
func subwayIDFor(routeShortName string) string {
	for _, entry := range subwayIDs {
		if strings.Contains(routeShortName, entry.key) {
			return entry.id
		}
	}
	return ""
}
