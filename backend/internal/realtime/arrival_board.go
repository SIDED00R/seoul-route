package realtime

import (
	"context"
	"sort"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
)

// arrivalsMax 는 한 번에 알려 주는 다음 열차 수.
const arrivalsMax = 3

// overdueLimit 은 어림한 도착 시각이 이만큼 지나도록 도착 표시가 없는 열차를 버리는 기준이다. 측정 없이 정한 값이다.
const overdueLimit = time.Minute

var kst = time.FixedZone("KST", 9*3600)

// Arrival 은 승강장에 들어올 열차 하나다.
type Arrival struct {
	Seconds     int    `json:"seconds"`             // 지금부터 도착까지
	Estimated   bool   `json:"estimated,omitempty"` // 열차가 있는 역에서 시간표 소요 시간으로 어림한 값
	Destination string `json:"destination"`
	Express     bool   `json:"express,omitempty"`
	Platform    string `json:"platform,omitempty"`
}

// ArrivalBoard 는 역에서 기다리는 사람이 탈 수 있는 다음 열차를 찾는다.
type ArrivalBoard struct {
	Subway   *SubwayClient
	Patterns *railpattern.Index
	Now      func() time.Time // 테스트용. nil 이면 time.Now
}

// Next 는 line 의 station 에서 next 방면으로 가서 to 에 서는 열차를 이른 순으로 최대 arrivalsMax 편 돌려준다. 실시간
// 도착정보가 없는 노선이면 비어 있다.
func (b *ArrivalBoard) Next(ctx context.Context, line, station, next, to string) ([]Arrival, error) {
	id := subwayIDFor(line)
	if id == "" {
		return nil, nil
	}
	trains, err := b.Subway.Trains(ctx, apiStationName(id, baseName(station)))
	if err != nil {
		return nil, err
	}
	var arrivals []Arrival
	for _, train := range trains {
		direction := gtfsStationName(id, train.NextStop)
		if train.SubwayID != id || direction == "" ||
			!b.Patterns.SameDirection(line, station, next, direction) {
			continue
		}
		service := b.Patterns.FindService(railpattern.Train{Line: line, Station: station, Next: direction,
			Destination: gtfsStationName(id, train.Destination), Location: gtfsStationName(id, train.Location),
			Express: train.Express}, to)
		if !service.Stops {
			continue
		}
		train.Express = service.Express // 실시간 도착정보는 급행을 일반으로 주기도 한다(실측)
		seconds, ok := b.secondsUntil(line, station, id, train)
		if !ok {
			continue
		}
		arrivals = append(arrivals, Arrival{Seconds: seconds, Estimated: !train.Known,
			Destination: baseName(train.Destination), Express: service.Express, Platform: service.Platform})
	}
	sort.SliceStable(arrivals, func(i, j int) bool { return arrivals[i].Seconds < arrivals[j].Seconds })
	return arrivals[:min(len(arrivals), arrivalsMax)], nil
}

// secondsUntil 은 train 이 station 에 닿기까지의 초다. 실시간 값이 없으면 열차가 있는 역부터의 시간표 소요 시간에서 그
// 위치를 받은 뒤 지난 시간을 뺀다. 알 수 없거나 이미 지나간 열차면 false.
func (b *ArrivalBoard) secondsUntil(line, station, id string, train SubwayTrain) (int, bool) {
	seconds := train.ETASeconds
	if !train.Known {
		travel, ok := b.Patterns.TravelSeconds(line, gtfsStationName(id, train.Location), station, train.Express)
		if !ok {
			return 0, false
		}
		seconds = travel
		if elapsed := b.now().Sub(train.ReportedAt); elapsed > 0 && !train.ReportedAt.IsZero() {
			seconds -= int(elapsed.Seconds())
		}
	}
	return max(seconds, 0), seconds > -int(overdueLimit.Seconds())
}

func (b *ArrivalBoard) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}
