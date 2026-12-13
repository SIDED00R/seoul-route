package realtime

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// MaxItineraries: 검색당 실시간 보정(탑승·도착 시각 이동)을 거는 상위 후보 수. 그 밖의 후보도 첫 탑승 버스가
// endedDrops 조건(막차대, 심야버스 제외)이면 운행종료를 보려고 노선 도착정보를 조회하므로(firstBusEnded, 노선 캐시 공유)
// 검색당 콜 수의 상한은 아니다.
const MaxItineraries = 8

// Corrector 는 itinerary 의 첫 대중교통 탑승 대기를 실시간 도착으로 바꾼다. Bus/Subway 가 nil 이면 그 수단은 건너뛴다.
type Corrector struct {
	Bus    *BusClient
	Subway *SubwayClient
	Log    *slog.Logger
	Now    func() time.Time // 테스트용. nil 이면 time.Now
}

// Adjust 는 "지금 출발" 후보들의 상위 MaxItineraries 개의 첫 탑승을 보정한 사본을 돌려준다. 실패한 후보는 시간표 값
// 그대로. 모든 후보 중 첫 탑승 버스가 그 정류장에서 실시간 "운행종료" 인 후보는 뺀다(막차대·심야버스 조건 endedDrops).
func (c *Corrector) Adjust(ctx context.Context, its []otp.Itinerary) []otp.Itinerary {
	now := time.Now()
	if c.Now != nil {
		now = c.Now()
	}
	out := make([]otp.Itinerary, 0, len(its))
	for i, it := range its {
		var ended bool
		if i < MaxItineraries {
			it, _, ended = c.adjustOne(ctx, now, it) // 보정 실패라도 실시간 다음 차 목록은 실릴 수 있다
		} else {
			ended = c.firstBusEnded(ctx, it)
		}
		if ended {
			continue
		}
		out = append(out, it)
	}
	return out
}

// adjustOne 은 첫 탑승을 보정한 사본과 보정 여부, 첫 탑승 버스가 endedDrops 조건에서 "운행종료" 인지를 돌려준다.
func (c *Corrector) adjustOne(ctx context.Context, now time.Time, it otp.Itinerary) (otp.Itinerary, bool, bool) {
	k := firstTransit(it.Legs)
	if k < 0 {
		return it, false, false
	}
	leg := it.Legs[k]
	it.Legs = append([]otp.Leg(nil), it.Legs...) // 입력 슬라이스를 건드리지 않도록 복사한 뒤 수정한다
	sched, err := time.Parse(time.RFC3339, leg.Start)
	if err != nil {
		return it, false, false
	}
	earliest := now.Add(time.Duration(accessSeconds(it, k)) * time.Second) // 이보다 먼저 오는 차는 못 탄다
	var eta []int
	switch {
	case leg.Mode == "BUS" && c.Bus != nil:
		var ended bool
		if eta, ended = c.busETA(ctx, leg); ended && endedDrops(leg, sched) {
			return it, false, true
		}
	case (leg.Mode == "SUBWAY" || leg.Mode == "RAIL") && c.Subway != nil:
		eta = c.subwayETA(ctx, leg)
	default:
		return it, false, false
	}
	// 상류 API의 응답 순서는 보장되지 않는다. 가장 빨리 탈 수 있는 차를 고르고 앱의 다음 차 목록도 시간순으로 보낸다.
	sort.Ints(eta)
	board := firstAfter(eta, now, earliest)
	// 앱의 "다음 차 N분 후" 표시용. 이미 지나간 차(음수)는 뺀다.
	for _, s := range eta {
		if s >= 0 && len(it.Legs[k].RealtimeArrivalsSeconds) < 3 {
			it.Legs[k].RealtimeArrivalsSeconds = append(it.Legs[k].RealtimeArrivalsSeconds, s)
		}
	}
	if board.IsZero() {
		return it, false, false
	}
	it, ok := shiftToBoarding(it, k, board.Sub(sched), now)
	return it, ok, false
}

// firstAfter 는 now 에서 eta 초 뒤에 오는 차 가운데 earliest 이후 첫 차의 시각이다. 없으면 zero. eta 는 오름차순이어야 한다.
func firstAfter(eta []int, now, earliest time.Time) time.Time {
	for _, s := range eta {
		if t := now.Add(time.Duration(s) * time.Second); !t.Before(earliest) {
			return t
		}
	}
	return time.Time{}
}

// firstTransit 은 첫 대중교통 leg 의 위치다. 없으면 -1.
func firstTransit(legs []otp.Leg) int {
	for i, l := range legs {
		if l.TransitLeg {
			return i
		}
	}
	return -1
}

// accessSeconds 는 k 번째 leg 의 탑승 정류장까지 걸리는 시간(초): 접근 leg 합 + 경유지 체류·앵커링 경유지 환승 여유.
// 시간표상 대기는 넣지 않는다(그 사이 오는 차는 탄다).
func accessSeconds(it otp.Itinerary, k int) float64 {
	var access float64
	for _, l := range it.Legs[:k] {
		access += l.DurationSeconds + l.StaySeconds + l.ViaTransferSeconds
	}
	// 역 앵커링이 여정 Start 앞에 벌려 둔 역 진입 틈(route.applyStationSlack)도 접근시간이다.
	if st, e1 := time.Parse(time.RFC3339, it.Start); e1 == nil {
		if f, e2 := time.Parse(time.RFC3339, it.Legs[0].Start); e2 == nil && f.After(st) {
			access += f.Sub(st).Seconds()
		}
	}
	return access
}

// shiftToBoarding 은 k 번째 leg 의 탑승이 delta 만큼 옮겨진 여정과, 옮겼는지를 돌려준다.
func shiftToBoarding(it otp.Itinerary, k int, delta time.Duration, now time.Time) (otp.Itinerary, bool) {
	// 첫 탑승 leg 부터 다음 대중교통 탑승 직전 leg 까지는 delta 만큼 옮기고, 탑승 전 leg 와 출발도 같이 옮기되
	// 출발이 now 보다 앞서지는 않게 한다(그만큼은 정류장에서 기다린다). 다음 대중교통 탑승부터의 leg 와 End 의
	// 이동량은 laterShifts(transfer_connect.go)가 정한다. RealtimeDeltaSeconds 는 End 이동량(tail)이다.
	// 소요시간은 옮긴 Start·End 로 다시 재되, Start·End 차이에 들어 있지 않은 몫(대중교통 탑승 앞 도보의 횡단보도
	// 대기)은 그대로 얹는다.
	later, tail := laterShifts(it.Legs, k, delta)
	start, err := time.Parse(time.RFC3339, it.Start)
	if err != nil {
		return it, false
	}
	extra := 0.0
	if e0, err0 := time.Parse(time.RFC3339, it.End); err0 == nil {
		extra = it.DurationSeconds - e0.Sub(start).Seconds()
	}
	pre := delta
	if start.Add(delta).Before(now) {
		pre = now.Sub(start)
	}
	for i := range it.Legs {
		d := delta
		switch {
		case i < k:
			d = pre
		case i > k:
			d = later[i]
		}
		it.Legs[i].Start = shift(it.Legs[i].Start, d)
		it.Legs[i].End = shift(it.Legs[i].End, d)
	}
	it.Start = shift(it.Start, pre)
	it.End = shift(it.End, tail)
	if s, e1 := time.Parse(time.RFC3339, it.Start); e1 == nil {
		if e, e2 := time.Parse(time.RFC3339, it.End); e2 == nil {
			it.DurationSeconds = e.Sub(s).Seconds() + extra
		}
	}
	it.Realtime = true
	it.RealtimeDeltaSeconds = tail.Seconds()
	return it, true
}

// busETA: RouteID "seoul:B_100100063" → busRouteId, FromStopID "seoul:BS_123000354" → stId. 두 번째 값은 그 정류장이
// "운행종료" 인지(조회 실패·정보 없음이면 false).
func (c *Corrector) busETA(ctx context.Context, leg otp.Leg) ([]int, bool) {
	rid, ok1 := strings.CutPrefix(afterColon(leg.RouteID), "B_")
	sid, ok2 := strings.CutPrefix(afterColon(leg.FromStopID), "BS_")
	if !ok1 || !ok2 {
		return nil, false
	}
	a, found, err := c.Bus.Arrival(ctx, rid, sid)
	if err != nil {
		c.warn("bus arrival", err)
		return nil, false
	}
	if !found {
		return nil, false
	}
	return a.ExpectedSeconds, a.Ended
}

// subwayETA: 역 기준명("서울(4호선)" → "서울")의 열차 중 같은 노선(subwayId)·같은 방면(다음 정차역)인 것.
func (c *Corrector) subwayETA(ctx context.Context, leg otp.Leg) []int {
	id := SubwayIDFor(leg.Route)
	if id == "" {
		return nil
	}
	station := baseName(leg.FromName)
	next := baseName(leg.NextStop)
	trains, err := c.Subway.Trains(ctx, station)
	if err != nil {
		c.warn("subway arrival", err)
		return nil
	}
	var eta []int
	for _, t := range trains {
		if t.SubwayID == id && t.Known && baseName(t.NextStop) == next {
			eta = append(eta, t.ETASeconds)
		}
	}
	return eta
}

func (c *Corrector) warn(msg string, err error) {
	if c.Log != nil {
		c.Log.Warn(msg, "err", err)
	}
}

func afterColon(s string) string {
	if _, after, ok := strings.Cut(s, ":"); ok {
		return after
	}
	return s
}

// baseName 은 "서울(4호선)" → "서울", "신촌(경의중앙선)" → "신촌".
func baseName(name string) string {
	if i := strings.Index(name, "("); i >= 0 {
		name = name[:i]
	}
	return strings.TrimSpace(name)
}

func shift(rfc string, d time.Duration) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return rfc
	}
	return t.Add(d).Format(time.RFC3339)
}
