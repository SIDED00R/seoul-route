// Package realtime 은 검색 결과의 첫 대중교통 탑승 대기를 실시간 도착정보로 바꾼다.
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

// cacheTTL: 같은 노선·역의 도착정보를 이 시간 안에는 다시 부르지 않는다. 개발계정 하루 1,000콜 한도 대비.
const cacheTTL = 30 * time.Second

// BusArrival 은 한 정류장의 다음 차 도착 예정(초). 값이 없으면 nil.
type BusArrival struct {
	ExpectedSeconds []int // 첫 차, 둘째 차 순. "출발대기"·"운행종료" 는 제외. 캐시 경과시간을 뺀 값이라 음수(이미 지나감)일 수 있다
	Ended           bool  // 첫 차 자리가 "운행종료": 이 정류장에 오늘 더 올 차가 없다
}

// BusClient 는 서울 버스 도착정보 getArrInfoByRouteAll(노선 전체 정류장) 클라이언트.
// 노선당 1콜로 모든 정류장의 exps1/exps2 를 받아 캐시한다.
type BusClient struct {
	Key  string
	HTTP *http.Client
	Base string // 기본 http://ws.bus.go.kr (443 미개방)

	mutex sync.Mutex
	cache map[string]busEntry // busRouteId → 정류장별 도착
}

type busEntry struct {
	at    time.Time
	stops map[string]BusArrival // stId → 도착
}

// Arrival 은 노선 routeID(서울 busRouteId) 의 정류장 stationID 다음 차 도착 예정을 돌려준다.
func (c *BusClient) Arrival(ctx context.Context, routeID, stationID string) (BusArrival, bool, error) {
	c.mutex.Lock()
	entry, ok := c.cache[routeID]
	c.mutex.Unlock()
	if !ok || time.Since(entry.at) > cacheTTL {
		stops, err := c.fetch(ctx, routeID)
		if err != nil {
			return BusArrival{}, false, err
		}
		entry = busEntry{at: time.Now(), stops: stops}
		c.mutex.Lock()
		if c.cache == nil {
			c.cache = map[string]busEntry{}
		}
		c.cache[routeID] = entry
		c.mutex.Unlock()
	}
	arrival, ok := entry.stops[stationID]
	if !ok {
		return BusArrival{}, false, nil
	}
	// 캐시의 ETA 는 조회 시각 기준 상대값이다. 지금 기준으로 쓰려면 경과시간을 뺀다(사본에 — 캐시는 그대로).
	age := int(time.Since(entry.at).Seconds())
	out := BusArrival{ExpectedSeconds: make([]int, len(arrival.ExpectedSeconds)), Ended: arrival.Ended}
	for i, seconds := range arrival.ExpectedSeconds {
		out.ExpectedSeconds[i] = seconds - age
	}
	return out, true, nil
}

type busArrivalResponse struct {
	MessageHeader struct {
		HeaderCode    string `json:"headerCd"`
		HeaderMessage string `json:"headerMsg"`
	} `json:"msgHeader"`
	MessageBody struct {
		ItemList []struct {
			StationID        string `json:"stId"`
			ArrivalMessage1  string `json:"arrmsg1"`
			ArrivalMessage2  string `json:"arrmsg2"`
			ExpectedSeconds1 string `json:"exps1"`
			ExpectedSeconds2 string `json:"exps2"`
		} `json:"itemList"`
	} `json:"msgBody"`
}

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
		// url.Error 에 키가 든 URL 이 실리므로 원문은 남기지 않는다.
		return nil, fmt.Errorf("bus arrival: 요청 실패")
	}
	defer response.Body.Close()
	var out busArrivalResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("bus arrival: 응답 파싱 실패 (HTTP %d): %w", response.StatusCode, err)
	}
	if out.MessageHeader.HeaderCode != "0" {
		return nil, fmt.Errorf("bus arrival: %s (%s)", out.MessageHeader.HeaderMessage, out.MessageHeader.HeaderCode)
	}
	stops := make(map[string]BusArrival, len(out.MessageBody.ItemList))
	for _, item := range out.MessageBody.ItemList {
		arrival := BusArrival{Ended: strings.Contains(item.ArrivalMessage1, "운행종료")}
		pairs := [][2]string{{item.ArrivalMessage1, item.ExpectedSeconds1}, {item.ArrivalMessage2, item.ExpectedSeconds2}}
		for _, pair := range pairs {
			if seconds, ok := busETA(pair[0], pair[1]); ok {
				arrival.ExpectedSeconds = append(arrival.ExpectedSeconds, seconds)
			}
		}
		stops[item.StationID] = arrival
	}
	return stops, nil
}

// busETA 는 arrmsg("3분12초후[2번째 전]", "곧 도착", "출발대기", "운행종료")와 expectedSeconds(초)로 도착 초를 정한다.
// 출발대기·운행종료·빈 값은 예측 없음. "곧 도착" 은 expectedSeconds 가 0 이어도 0초로 본다.
func busETA(message, expectedSeconds string) (int, bool) {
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
