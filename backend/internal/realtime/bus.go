// Package realtime 은 실시간 도착정보로 검색 결과의 첫 대중교통 탑승 대기를 바꾸고, 승강장에 들어올 다음 열차 목록을 만든다.
package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// cacheTTL: 같은 노선·역의 도착정보를 이 시간 안에는 다시 부르지 않는다. 개발계정 하루 1,000콜 한도 대비.
	cacheTTL = 30 * time.Second
	// unknownRouteTTL: 서울 API 가 모른다고 한 경기 노선을 이 시간 안에는 서울 API 에 다시 묻지 않는다.
	unknownRouteTTL = time.Hour
	// noResultCode 는 서울과 경기도 버스 API 가 "결과가 없습니다" 로 답할 때의 코드다.
	noResultCode = "4"
)

// BusArrival 은 한 정류장의 다음 차 도착 예정(초). 값이 없으면 nil.
type BusArrival struct {
	ExpectedSeconds []int // 첫 차, 둘째 차 순. "출발대기"·"운행종료" 는 제외. 캐시 경과시간을 뺀 값이라 음수(이미 지나감)일 수 있다
	Ended           bool  // 첫 차 자리가 "운행종료". 첫차 전에도 이렇게 온다(TrustsBusEnded)
}

// BusClient 는 서울 버스 도착정보 getArrInfoByRouteAll(노선 전체 정류장) 클라이언트.
// 노선당 1콜로 모든 정류장의 exps1/exps2 를 받아 캐시한다.
type BusClient struct {
	Key      string
	HTTP     *http.Client
	Base     string             // 기본 http://ws.bus.go.kr (443 미개방)
	Gyeonggi *GyeonggiBusClient // 서울 API 가 모르는 경기 노선을 묻는 곳. nil 이면 그 노선은 예측이 없다
	Now      func() time.Time   // 테스트용. nil 이면 time.Now

	mutex sync.Mutex
	cache map[string]busEntry // busRouteId → 정류장별 도착
}

// busEntry 는 한 번 부른 결과다. arrivals 의 키는 서울 API 면 정류장 ID, 경기 API 면 노선 ID 이고, 서울 API 가 모르는 경기
// 노선이면 arrivals 가 nil 이다.
type busEntry struct {
	at       time.Time
	arrivals map[string]BusArrival
}

func (e busEntry) isFresh(now time.Time) bool {
	if e.arrivals == nil {
		return now.Sub(e.at) <= unknownRouteTTL
	}
	return now.Sub(e.at) <= cacheTTL
}

// arrival 은 id 의 도착 예정을 now 기준으로 돌려준다. 캐시의 ETA 는 조회 시각 기준이라 경과시간을 뺀다(사본에).
func (e busEntry) arrival(id string, now time.Time) (BusArrival, bool) {
	arrival, ok := e.arrivals[id]
	if !ok {
		return BusArrival{}, false
	}
	ageSeconds := int(now.Sub(e.at).Seconds())
	out := BusArrival{ExpectedSeconds: make([]int, len(arrival.ExpectedSeconds)), Ended: arrival.Ended}
	for i, seconds := range arrival.ExpectedSeconds {
		out.ExpectedSeconds[i] = seconds - ageSeconds
	}
	return out, true
}

func (c *BusClient) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// FetchArrival 은 노선 routeID(서울 busRouteId) 의 정류장 stationID 다음 차 도착 예정을 돌려준다.
func (c *BusClient) FetchArrival(ctx context.Context, routeID, stationID string) (BusArrival, bool, error) {
	c.mutex.Lock()
	entry, ok := c.cache[routeID]
	c.mutex.Unlock()
	if !ok || !entry.isFresh(c.now()) {
		stops, err := c.fetch(ctx, routeID)
		if err != nil {
			return BusArrival{}, false, err
		}
		entry = busEntry{at: c.now(), arrivals: stops}
		c.mutex.Lock()
		if c.cache == nil {
			c.cache = map[string]busEntry{}
		}
		c.cache[routeID] = entry
		c.mutex.Unlock()
	}
	if entry.arrivals == nil && c.Gyeonggi != nil {
		return c.Gyeonggi.FetchArrival(ctx, routeID, stationID)
	}
	arrival, ok := entry.arrival(stationID, c.now())
	return arrival, ok, nil
}

// FetchArrivalByGTFSID 는 경로 응답의 노선 ID("seoul:B_100100063")와 정류장 ID("seoul:BS_123000354")로 FetchArrival 을
// 부른다. 버스의 ID 가 아니면 false.
func (c *BusClient) FetchArrivalByGTFSID(ctx context.Context, routeID, stopID string) (BusArrival, bool, error) {
	busRouteID, isBusRoute := strings.CutPrefix(afterColon(routeID), "B_")
	stationID, isBusStop := strings.CutPrefix(afterColon(stopID), "BS_")
	if !isBusRoute || !isBusStop {
		return BusArrival{}, false, nil
	}
	return c.FetchArrival(ctx, busRouteID, stationID)
}

type busArrivalResponse struct {
	MessageHeader struct {
		HeaderCode    string `json:"headerCd"`
		HeaderMessage string `json:"headerMsg"`
	} `json:"msgHeader"`
	MessageBody struct {
		ItemList []busArrivalItem `json:"itemList"`
	} `json:"msgBody"`
}

type busArrivalItem struct {
	StationID        string `json:"stId"`
	ArrivalMessage1  string `json:"arrmsg1"`
	ArrivalMessage2  string `json:"arrmsg2"`
	ExpectedSeconds1 string `json:"exps1"`
	ExpectedSeconds2 string `json:"exps2"`
}

// fetch 는 노선의 정류장별 도착을 받는다. 결과가 없다고 답하면 경기 노선은 nil, 물을 곳이 더 없는 그 밖의 노선은 빈 map 이다.
func (c *BusClient) fetch(ctx context.Context, routeID string) (map[string]BusArrival, error) {
	base := c.Base
	if base == "" {
		base = "http://ws.bus.go.kr"
	}
	query := url.Values{"serviceKey": {c.Key}, "busRouteId": {routeID}, "resultType": {"json"}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		base+"/api/rest/arrive/getArrInfoByRouteAll?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, fmt.Errorf("bus arrival: %w", withoutURL(err))
	}
	defer response.Body.Close()
	var out busArrivalResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("bus arrival: 응답 파싱 실패 (HTTP %d): %w", response.StatusCode, err)
	}
	switch out.MessageHeader.HeaderCode {
	case "0":
	case noResultCode:
		if strings.HasPrefix(routeID, gyeonggiRoutePrefix) {
			return nil, nil
		}
		return map[string]BusArrival{}, nil
	default:
		return nil, fmt.Errorf("bus arrival: %s (%s)", out.MessageHeader.HeaderMessage, out.MessageHeader.HeaderCode)
	}
	return groupByStation(out.MessageBody.ItemList), nil
}

func groupByStation(items []busArrivalItem) map[string]BusArrival {
	stops := make(map[string]BusArrival, len(items))
	for _, item := range items {
		arrival := BusArrival{Ended: strings.Contains(item.ArrivalMessage1, "운행종료")}
		pairs := [][2]string{{item.ArrivalMessage1, item.ExpectedSeconds1}, {item.ArrivalMessage2, item.ExpectedSeconds2}}
		for _, pair := range pairs {
			if seconds, ok := parseBusETA(pair[0], pair[1]); ok {
				arrival.ExpectedSeconds = append(arrival.ExpectedSeconds, seconds)
			}
		}
		stops[item.StationID] = arrival
	}
	return stops
}

// withoutURL 은 요청 오류에서 키가 든 URL 을 떼고 원인만 남긴다.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

// parseBusETA 는 arrmsg("3분12초후[2번째 전]", "곧 도착", "출발대기", "운행종료")와 expectedSeconds(초)로 도착 초를 정한다.
// 출발대기·운행종료·빈 값은 예측 없음. "곧 도착" 은 expectedSeconds 가 0 이어도 0초로 본다.
func parseBusETA(message, expectedSeconds string) (int, bool) {
	message = strings.TrimSpace(message)
	if message == "" || strings.Contains(message, "출발대기") || strings.Contains(message, "운행종료") {
		return 0, false
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(expectedSeconds))
	if err != nil || seconds < 0 {
		return 0, false
	}
	return seconds, true
}
