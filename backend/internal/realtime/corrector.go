package realtime

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// maxItineraries: 검색당 실시간 보정(탑승·도착 시각 이동)을 거는 상위 후보 수. 그 밖의 후보도 첫 탑승 버스가
// endedDrops 조건(막차대, 심야버스 제외)이면 운행종료를 보려고 노선 도착정보를 조회하므로(firstBusEnded, 노선 캐시 공유)
// 검색당 콜 수의 상한은 아니다.
const maxItineraries = 8

// adjustTimeout 은 검색 하나가 실시간 도착정보를 기다리는 시간의 상한이다. 넘으면 도착정보를 받지 못한 후보는 시간표 값 그대로다.
const adjustTimeout = 10 * time.Second

// Corrector 는 itinerary 의 첫 대중교통 탑승 대기를 실시간 도착으로 바꾼다. Bus/Subway 가 nil 이면 그 수단은 건너뛴다.
type Corrector struct {
	Bus    *BusClient
	Subway *SubwayClient
	Log    *slog.Logger
	Now    func() time.Time // 테스트용. nil 이면 time.Now
}

// Adjust 는 "지금 출발" 후보들의 상위 maxItineraries 개의 첫 탑승을 보정한 사본을 돌려준다. 실패한 후보는 시간표 값
// 그대로. 모든 후보 중 첫 탑승 버스가 그 정류장에서 실시간 "운행종료" 인 후보는 뺀다(막차대·심야버스 조건 endedDrops).
func (c *Corrector) Adjust(ctx context.Context, itineraries []otp.Itinerary) []otp.Itinerary {
	ctx, cancel := context.WithTimeout(ctx, adjustTimeout)
	defer cancel()
	now := time.Now()
	if c.Now != nil {
		now = c.Now()
	}
	out := make([]otp.Itinerary, 0, len(itineraries))
	for i, itinerary := range itineraries {
		var ended bool
		if i < maxItineraries {
			itinerary, ended = c.adjustOne(ctx, now, itinerary)
		} else {
			ended = c.firstBusEnded(ctx, itinerary)
		}
		if ended {
			continue
		}
		out = append(out, itinerary)
	}
	return out
}

// adjustOne 은 첫 탑승을 보정한 사본과, 첫 탑승 버스가 endedDrops 조건에서 "운행종료" 인지를 돌려준다.
func (c *Corrector) adjustOne(ctx context.Context, now time.Time, itinerary otp.Itinerary) (otp.Itinerary, bool) {
	k := firstTransit(itinerary.Legs)
	if k < 0 {
		return itinerary, false
	}
	leg := itinerary.Legs[k]
	itinerary.Legs = append([]otp.Leg(nil), itinerary.Legs...) // 입력 슬라이스를 건드리지 않도록 복사한 뒤 수정한다
	scheduled, err := time.Parse(time.RFC3339, leg.Start)
	if err != nil {
		return itinerary, false
	}
	earliest := now.Add(time.Duration(accessSeconds(itinerary, k)) * time.Second) // 이보다 먼저 오는 차는 못 탄다
	var eta []int
	switch {
	case leg.Mode == "BUS" && c.Bus != nil:
		var ended bool
		if eta, ended = c.busETA(ctx, leg); ended && endedDrops(leg, scheduled) {
			return itinerary, true
		}
	case (leg.Mode == "SUBWAY" || leg.Mode == "RAIL") && c.Subway != nil:
		eta = c.subwayETA(ctx, leg)
	default:
		return itinerary, false
	}
	// 상류 API의 응답 순서는 보장되지 않는다. 가장 빨리 탈 수 있는 차를 고르고 앱의 다음 차 목록도 시간순으로 보낸다.
	sort.Ints(eta)
	board := firstAfter(eta, now, earliest)
	// 앱의 "다음 차 N분 후" 표시용. 이미 지나간 차(음수)는 뺀다.
	for _, seconds := range eta {
		if seconds >= 0 && len(itinerary.Legs[k].RealtimeArrivalsSeconds) < 3 {
			itinerary.Legs[k].RealtimeArrivalsSeconds = append(itinerary.Legs[k].RealtimeArrivalsSeconds, seconds)
		}
	}
	if board.IsZero() {
		return itinerary, false
	}
	return shiftToBoarding(itinerary, k, board.Sub(scheduled), now), false
}

// firstAfter 는 now 에서 eta 초 뒤에 오는 차 가운데 earliest 이후 첫 차의 시각이다. 없으면 zero. eta 는 오름차순이어야 한다.
func firstAfter(eta []int, now, earliest time.Time) time.Time {
	for _, seconds := range eta {
		if parsed := now.Add(time.Duration(seconds) * time.Second); !parsed.Before(earliest) {
			return parsed
		}
	}
	return time.Time{}
}

// firstTransit 은 첫 대중교통 leg 의 위치다. 없으면 -1.
func firstTransit(legs []otp.Leg) int {
	for i, leg := range legs {
		if leg.TransitLeg {
			return i
		}
	}
	return -1
}

// accessSeconds 는 k 번째 leg 의 탑승 정류장까지 걸리는 시간(초): 접근 leg 합 + 경유지 체류·앵커링 경유지 환승 여유.
// 시간표상 대기는 넣지 않는다(그 사이 오는 차는 탄다).
func accessSeconds(itinerary otp.Itinerary, k int) float64 {
	var access float64
	for _, leg := range itinerary.Legs[:k] {
		access += leg.DurationSeconds + leg.StaySeconds + leg.ViaTransferSeconds
	}
	// 첫 leg 앞에 벌려 둔 역 진입(route.applyStationSlack)과 건물을 나오는(route.addBuildingTimes) 틈도 접근시간이다.
	if startTime, err1 := time.Parse(time.RFC3339, itinerary.Start); err1 == nil {
		if firstStart, err2 := time.Parse(time.RFC3339, itinerary.Legs[0].Start); err2 == nil && firstStart.After(startTime) {
			access += firstStart.Sub(startTime).Seconds()
		}
	}
	return access
}

// shiftToBoarding 은 k 번째 leg 의 탑승이 delta 만큼 옮겨진 여정을 돌려준다. 탑승 전 leg 와 출발도 같이 옮기되
// 출발이 now 보다 앞서지 않게 하고(그만큼은 정류장에서 기다린다), 그 뒤 leg 와 도착은 laterShifts 가 정한 만큼 옮긴다.
func shiftToBoarding(itinerary otp.Itinerary, k int, delta time.Duration, now time.Time) otp.Itinerary {
	later, tail := laterShifts(itinerary.Legs, k, delta)
	start, err := time.Parse(time.RFC3339, itinerary.Start)
	if err != nil {
		return itinerary
	}
	// Start·End 차이에 들어 있지 않은 소요(대중교통 탑승 앞 도보의 횡단보도 대기)는 옮긴 뒤에도 그대로 얹는다.
	extra := 0.0
	if end, err0 := time.Parse(time.RFC3339, itinerary.End); err0 == nil {
		extra = itinerary.DurationSeconds - end.Sub(start).Seconds()
	}
	lead := delta
	if start.Add(delta).Before(now) {
		lead = now.Sub(start)
	}
	for i := range itinerary.Legs {
		offset := delta
		switch {
		case i < k:
			offset = lead
		case i > k:
			offset = later[i]
		}
		itinerary.Legs[i].Start = shift(itinerary.Legs[i].Start, offset)
		itinerary.Legs[i].End = shift(itinerary.Legs[i].End, offset)
	}
	itinerary.Start = shift(itinerary.Start, lead)
	itinerary.End = shift(itinerary.End, tail)
	if shiftedStart, err1 := time.Parse(time.RFC3339, itinerary.Start); err1 == nil {
		if shiftedEnd, err2 := time.Parse(time.RFC3339, itinerary.End); err2 == nil {
			itinerary.DurationSeconds = shiftedEnd.Sub(shiftedStart).Seconds() + extra
		}
	}
	itinerary.Realtime = true
	itinerary.RealtimeDeltaSeconds = tail.Seconds()
	return itinerary
}

// busETA: RouteID "seoul:B_100100063" → busRouteId, FromStopID "seoul:BS_123000354" → stId. 두 번째 값은 그 정류장이
// "운행종료" 인지(조회 실패·정보 없음이면 false).
func (c *Corrector) busETA(ctx context.Context, leg otp.Leg) ([]int, bool) {
	routeID, ok1 := strings.CutPrefix(afterColon(leg.RouteID), "B_")
	stopID, ok2 := strings.CutPrefix(afterColon(leg.FromStopID), "BS_")
	if !ok1 || !ok2 {
		return nil, false
	}
	arrival, found, err := c.Bus.Arrival(ctx, routeID, stopID)
	if err != nil {
		c.warn("bus arrival", err)
		return nil, false
	}
	if !found {
		return nil, false
	}
	return arrival.ExpectedSeconds, arrival.Ended
}

// subwayETA: 역 기준명("서울(4호선)" → "서울")의 열차 중 같은 노선(subwayId)·같은 방면(다음 정차역)인 것.
func (c *Corrector) subwayETA(ctx context.Context, leg otp.Leg) []int {
	id := subwayIDFor(leg.Route)
	if id == "" {
		return nil
	}
	next := baseName(leg.NextStop)
	nextInAPI := baseName(apiStationName(id, next))
	trains, err := c.Subway.Trains(ctx, apiStationName(id, baseName(leg.FromName)))
	if err != nil {
		c.warn("subway arrival", err)
		return nil
	}
	var eta []int
	for _, train := range trains {
		if train.SubwayID != id || !train.Known {
			continue
		}
		// GTX-A 는 역 이름이 "서울역" 인데 방면은 "서울" 로 온다.
		if direction := baseName(train.NextStop); direction == next || direction == nextInAPI {
			eta = append(eta, train.ETASeconds)
		}
	}
	return eta
}

func (c *Corrector) warn(message string, err error) {
	if c.Log != nil {
		c.Log.Warn(message, "err", err)
	}
}

func afterColon(text string) string {
	if _, after, ok := strings.Cut(text, ":"); ok {
		return after
	}
	return text
}

// baseName 은 "서울(4호선)" → "서울", "신촌(경의중앙선)" → "신촌".
func baseName(name string) string {
	if i := strings.Index(name, "("); i >= 0 {
		name = name[:i]
	}
	return strings.TrimSpace(name)
}

func shift(timestamp string, offset time.Duration) string {
	parsed, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return timestamp
	}
	return parsed.Add(offset).Format(time.RFC3339)
}
