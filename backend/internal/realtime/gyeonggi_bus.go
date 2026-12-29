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
	"sync"
	"time"
)

// gyeonggiRoutePrefix 는 경기도 버스 노선 ID 의 첫 자리다. 서울·경기·인천이 노선 ID 체계를 함께 쓴다.
const gyeonggiRoutePrefix = "2"

// GyeonggiBusClient 는 경기도 버스 도착정보 getBusArrivalListv2(정류장을 지나는 모든 노선) 클라이언트다. 이 API 는 운행이 끝난
// 노선도 예측 시간만 비워 보내므로(실측) Ended 를 채우지 않는다.
type GyeonggiBusClient struct {
	Key  string
	HTTP *http.Client
	Base string // 기본 https://apis.data.go.kr

	mutex sync.Mutex
	cache map[string]busEntry // stationId → 노선별 도착
}

// Arrival 은 정류장 stationID 에 노선 routeID 의 다음 차가 도착할 예정을 돌려준다.
func (c *GyeonggiBusClient) Arrival(ctx context.Context, routeID, stationID string) (BusArrival, bool, error) {
	c.mutex.Lock()
	entry, ok := c.cache[stationID]
	c.mutex.Unlock()
	if !ok || !entry.isFresh() {
		routes, err := c.fetch(ctx, stationID)
		if err != nil {
			return BusArrival{}, false, err
		}
		entry = busEntry{at: time.Now(), arrivals: routes}
		c.mutex.Lock()
		if c.cache == nil {
			c.cache = map[string]busEntry{}
		}
		c.cache[stationID] = entry
		c.mutex.Unlock()
	}
	arrival, ok := entry.arrival(routeID)
	return arrival, ok, nil
}

type gyeonggiArrivalResponse struct {
	Response struct {
		Header struct {
			Code    int    `json:"resultCode"`
			Message string `json:"resultMessage"`
		} `json:"msgHeader"`
		Body struct {
			Arrivals json.RawMessage `json:"busArrivalList"` // 노선이 하나뿐이면 배열이 아니라 객체로 온다
		} `json:"msgBody"`
	} `json:"response"`
}

type gyeonggiArrival struct {
	RouteID          int64           `json:"routeId"`
	PredictedSecond1 optionalSeconds `json:"predictTimeSec1"`
	PredictedSecond2 optionalSeconds `json:"predictTimeSec2"`
}

// optionalSeconds 는 숫자이거나, 값이 없으면 빈 문자열로 오는 초다. 없으면 -1 이다.
type optionalSeconds int

func (s *optionalSeconds) UnmarshalJSON(data []byte) error {
	if string(data) == `""` || string(data) == "null" {
		*s = -1
		return nil
	}
	var seconds int
	if err := json.Unmarshal(data, &seconds); err != nil {
		return err
	}
	*s = optionalSeconds(seconds)
	return nil
}

func (c *GyeonggiBusClient) fetch(ctx context.Context, stationID string) (map[string]BusArrival, error) {
	base := c.Base
	if base == "" {
		base = "https://apis.data.go.kr"
	}
	query := url.Values{"serviceKey": {c.Key}, "stationId": {stationID}, "format": {"json"}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		base+"/6410000/busarrivalservice/v2/getBusArrivalListv2?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		// url.Error 에 키가 든 URL 이 실리므로 원문은 남기지 않는다.
		return nil, errors.New("gyeonggi bus arrival: 요청 실패")
	}
	defer response.Body.Close()
	var out gyeonggiArrivalResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("gyeonggi bus arrival: 응답 파싱 실패 (HTTP %d): %w", response.StatusCode, err)
	}
	header := out.Response.Header
	if strconv.Itoa(header.Code) == noResultCode {
		return map[string]BusArrival{}, nil
	}
	if header.Code != 0 {
		return nil, fmt.Errorf("gyeonggi bus arrival: %s (%d)", header.Message, header.Code)
	}
	arrivals, err := decodeGyeonggiArrivals(out.Response.Body.Arrivals)
	if err != nil {
		return nil, fmt.Errorf("gyeonggi bus arrival: 도착 목록 파싱 실패: %w", err)
	}
	return groupByRoute(arrivals), nil
}

// groupByRoute 는 노선별 도착 예정이다. 한 정류장을 두 번 지나는 노선은 어느 쪽으로 가는 차인지 몰라 비운다.
func groupByRoute(arrivals []gyeonggiArrival) map[string]BusArrival {
	routes := make(map[string]BusArrival, len(arrivals))
	for _, item := range arrivals {
		routeID := strconv.FormatInt(item.RouteID, 10)
		if _, seen := routes[routeID]; seen {
			routes[routeID] = BusArrival{}
			continue
		}
		var arrival BusArrival
		for _, seconds := range []optionalSeconds{item.PredictedSecond1, item.PredictedSecond2} {
			if seconds >= 0 {
				arrival.ExpectedSeconds = append(arrival.ExpectedSeconds, int(seconds))
			}
		}
		routes[routeID] = arrival
	}
	return routes
}

func decodeGyeonggiArrivals(raw json.RawMessage) ([]gyeonggiArrival, error) {
	if len(raw) > 0 && raw[0] == '{' {
		var one gyeonggiArrival
		err := json.Unmarshal(raw, &one)
		return []gyeonggiArrival{one}, err
	}
	var arrivals []gyeonggiArrival
	err := json.Unmarshal(raw, &arrivals)
	return arrivals, err
}
