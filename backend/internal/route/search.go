package route

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// viaBoth 는 OTP 의 지하철 via 탐색과 구간별 탐색을 함께 실행한다. 구간별 탐색은 경유지마다 내렸다 다시 타므로, 2호선 성수와
// 6호선 응암에서 같은 열차를 이어 타고 지나는 여정은 via 탐색에서만 나온다(실측). 늦게 떠나 짧게 걸리는 지하철 여정도 via
// 탐색이 더한다(실측).
func (p *Planner) viaBoth(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	type result struct {
		itineraries []otp.Itinerary
		err         error
	}
	results := make(chan result, 2)
	go func() {
		subway := p.singleRequest(request)
		subway.Modes = transitOnlyModes("SUBWAY")
		itineraries, err := p.OTP.Plan(ctx, subway)
		results <- result{itineraries, err}
	}()
	go func() {
		itineraries, err := p.planSegmented(ctx, request)
		results <- result{itineraries, err}
	}()

	var (
		merged  []otp.Itinerary
		noRoute error
	)
	for range 2 {
		result := <-results
		switch {
		case result.err == nil:
			merged = append(merged, result.itineraries...)
		case errors.Is(result.err, otp.ErrNoRoute):
			noRoute = result.err
		default:
			return nil, result.err
		}
	}
	if len(merged) > 0 {
		return merged, nil
	}
	if noRoute == nil {
		noRoute = otp.ErrNoRoute
	}
	return nil, noRoute
}

// planSingle 은 전체 수단, 지하철 전용, 버스 전용 탐색 결과를 합친다.
func (p *Planner) planSingle(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	base := p.singleRequest(request)
	merged, firstErr, err := p.planVariants(ctx, base, singleVariants(request, base))
	if err != nil {
		return nil, err
	}
	if request.Arrive != nil {
		merged = p.dropLongRentals(request, merged) // 나누기는 출발 시각에서 앞으로 다시 탐색하므로 도착 시각 요청에는 못 쓴다
	} else {
		merged = p.fitRentals(ctx, request, request.Origin, request.Destination, request.Depart, merged)
	}
	if len(merged) > 0 {
		return merged, nil
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, otp.ErrNoRoute
}

// singleRequest 는 수단만 빼고 다 채운 OTP 요청이다.
func (p *Planner) singleRequest(request PlanRequest) otp.Request {
	base := otp.Request{
		Origin:                   otpCoordinate(request.Origin),
		Destination:              otpCoordinate(request.Destination),
		WalkSpeedMetersPerSecond: request.WalkSpeedMetersPerSecond,
		BikeSpeedMetersPerSecond: request.BikeSpeedMetersPerSecond,
		Depart:                   request.Depart,
		First:                    defaultFirst,
	}
	base.OriginStop, base.DestinationStop = p.anchor(request.Origin), p.anchor(request.Destination)
	if request.Arrive != nil {
		deadline := *request.Arrive
		base.Arrive = &deadline
	}
	if base.OriginStop != "" && request.Arrive == nil && entersStation(request.Origin) {
		base.Depart = entryDepart(request.Depart, p.now())
	}
	for _, via := range request.Via {
		base.Via = append(base.Via, otpCoordinate(via))
		base.ViaStops = append(base.ViaStops, p.anchor(via))
	}
	return base
}

// searchVariant 는 같은 요청을 수단·도착 시각만 바꿔 보내는 탐색 하나와 그 결과에서 쓸 후보를 고르는 keep.
type searchVariant struct {
	modes  otp.Modes
	arrive *time.Time
	keep   func(otp.Itinerary) bool
}

// singleVariants 는 전체 수단·지하철 전용·버스 전용 변형이다. 첫 변형(전체 수단)의 오류가 대표 오류다.
func singleVariants(request PlanRequest, base otp.Request) []searchVariant {
	all := func(otp.Itinerary) bool { return true }
	if request.Arrive == nil || base.DestinationStop == "" {
		return []searchVariant{
			{modesFor(ModeAny), base.Arrive, all},
			{transitOnlyModes("SUBWAY"), base.Arrive, all},
			{transitOnlyModes("BUS"), base.Arrive, all},
		}
	}
	// 승강장에서 내리는 후보는 이탈시간만큼 일찍 승강장에 닿아야 하므로 지정 시각 − 이탈시간으로 따로 찾는다.
	// 전체 수단은 두 번 요청해 지정 시각 결과에서 승강장에서 내리지 않는 후보를, 앞당긴 결과에서 내리는 후보를 쓴다.
	exit := request.Arrive.Add(-time.Duration(stationExitSeconds) * time.Second)
	notRail := func(itinerary otp.Itinerary) bool { return !alightsStationLast(itinerary) }
	return []searchVariant{
		{modesFor(ModeAny), base.Arrive, notRail},
		{modesFor(ModeAny), &exit, alightsStationLast},
		{transitOnlyModes("SUBWAY"), &exit, all},
		{transitOnlyModes("BUS"), base.Arrive, all},
	}
}

// planVariants 는 변형을 한꺼번에 탐색해 keep 이 고른 후보를 합친다. 경로 없음이 아닌 오류가 하나라도 있으면 err 이고,
// firstErr 는 첫 변형의 오류다.
func (p *Planner) planVariants(ctx context.Context, base otp.Request,
	variants []searchVariant) (merged []otp.Itinerary, firstErr, err error) {
	results := make([][]otp.Itinerary, len(variants))
	errs := make([]error, len(variants))
	var group sync.WaitGroup
	for i, variant := range variants {
		group.Add(1)
		go func() {
			defer group.Done()
			request := base
			request.Modes = variant.modes
			request.Arrive = variant.arrive
			results[i], errs[i] = p.OTP.Plan(ctx, request)
		}()
	}
	group.Wait()

	for i, variant := range variants {
		if errs[i] != nil && !errors.Is(errs[i], otp.ErrNoRoute) {
			return nil, nil, errs[i]
		}
		for _, itinerary := range results[i] {
			if variant.keep(itinerary) {
				merged = append(merged, itinerary)
			}
		}
	}
	return merged, errs[0], nil
}

func transitOnlyModes(mode string) otp.Modes {
	return otp.Modes{
		Transit: &otp.Transit{
			Access:   []string{"WALK"},
			Egress:   []string{"WALK"},
			Transfer: []string{"WALK"},
			Modes:    []otp.TransitMode{{Mode: mode}},
		},
		TransitOnly: true,
	}
}
