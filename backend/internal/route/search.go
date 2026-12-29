package route

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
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

// planSingle 은 경유지 없는 요청의 탐색(singleVariants) 결과를 합친다.
func (p *Planner) planSingle(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	base := p.singleRequest(request)
	merged, firstErr, err := p.planVariants(ctx, base, p.singleVariants(request, base))
	if err != nil {
		return nil, err
	}
	merged = slices.DeleteFunc(merged, func(itinerary otp.Itinerary) bool {
		return !satisfies(request.Modes[0], itinerary)
	})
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

// singleRequest 는 수단만 빼고 다 채운 OTP 요청이다. 출발 시각은 승강장에서 타는 탐색의 것이다(originDepart).
func (p *Planner) singleRequest(request PlanRequest) otp.Request {
	base := otp.Request{
		Origin:                   otpCoordinate(request.Origin),
		Destination:              otpCoordinate(request.Destination),
		WalkSpeedMetersPerSecond: request.WalkSpeedMetersPerSecond,
		BikeSpeedMetersPerSecond: request.BikeSpeedMetersPerSecond,
		Depart:                   p.originDepart(request, ModeAny),
		First:                    defaultFirst,
	}
	base.OriginStop, base.DestinationStop = p.anchor(request.Origin), p.anchor(request.Destination)
	if request.Arrive != nil {
		deadline := *request.Arrive
		base.Arrive = &deadline
	}
	for _, via := range request.Via {
		base.Via = append(base.Via, otpCoordinate(via))
		base.ViaStops = append(base.ViaStops, p.anchor(via))
	}
	return base
}

// lowWalkReluctance 는 덜 걷는 여정을 찾는 탐색의 걷기 비용 배수(OTP 기본은 2)다. 더 올려도 나오는 여정은 거의 같고
// 탐색만 느려진다(실측). 바꾸면 otp/router-config.json 과 deploy/otp/router-config.json 의 transferCacheRequests 도 바꾼다.
const lowWalkReluctance = 4.0

// searchVariant 는 같은 요청을 수단·시각·걷기 비용만 바꿔 보내는 탐색 하나와 그 결과에서 쓸 후보를 고르는 keep(nil 이면
// 모두)이다.
type searchVariant struct {
	modes          otp.Modes
	depart         *time.Time
	arrive         *time.Time
	walkReluctance float64
	keep           func(otp.Itinerary) bool
}

// singleVariants 는 고른 수단 그대로 찾는 탐색과, 목록에 고를 여정(labels.go)이 후보에 들게 하는 탐색이다. 첫 탐색의 오류가
// 대표 오류다.
func (p *Planner) singleVariants(request PlanRequest, base otp.Request) []searchVariant {
	mode := request.Modes[0]
	modes := p.modesBetween(mode, request.Origin, request.Destination)
	depart := p.originDepart(request, mode)
	variants := []searchVariant{{modes: modes, depart: depart, arrive: base.Arrive}}
	railArrive := base.Arrive
	if request.Arrive != nil && base.DestinationStop != "" {
		// 승강장에서 내리는 후보는 이탈시간만큼 일찍 승강장에 닿아야 하므로 지정 시각 − 이탈시간으로 따로 찾는다.
		// 고른 수단은 두 번 요청해 지정 시각 결과에서 승강장에서 내리지 않는 후보를, 앞당긴 결과에서 내리는 후보를 쓴다.
		exit := request.Arrive.Add(-time.Duration(stationExitSeconds) * time.Second)
		railArrive = &exit
		variants[0].keep = func(itinerary otp.Itinerary) bool { return !alightsStationLast(itinerary) }
		variants = append(variants, searchVariant{modes: modes, arrive: railArrive, keep: alightsStationLast})
	}
	if mode == ModeAny || mode == ModeTransit {
		variants = append(variants, searchVariant{modes: modesFor(ModeSubway), depart: depart, arrive: railArrive},
			searchVariant{modes: modesFor(ModeBus), depart: p.originDepart(request, ModeBus), arrive: base.Arrive})
	}
	if request.Origin.OnBoard { // 후보를 고르지 않는다
		return variants
	}
	variants = append(variants, searchVariant{modes: modesFor(transitModeOf(mode)), depart: depart, arrive: railArrive,
		walkReluctance: lowWalkReluctance})
	// 첫 탐색은 걷기와 따릉이 중 비용이 싼 하나만 주고, 둘 다 가장 싼 대중교통보다 훨씬 비싸면 버린다(OTP
	// nonTransitGeneralizedCostLimit). 심야에는 그 기준이 첫차라 걸어갈 수 있는 곳도 경로 없음이 된다.
	if mode == ModeAny {
		if p.canRentBetween(request.Origin, request.Destination) {
			variants = append(variants, searchVariant{modes: modesFor(ModeBike), depart: depart, arrive: base.Arrive})
		}
		if canWalkBetween(request) {
			variants = append(variants, searchVariant{modes: modesFor(ModeWalk), depart: depart, arrive: base.Arrive})
		}
	}
	return variants
}

// maxWalkOnlySeconds 는 걷기만 하는 길을 따로 찾는 직선거리의 상한을 걷는 시간으로 나타낸 값이다. 초기 제품값이다.
const maxWalkOnlySeconds = 3600.0

// canWalkBetween 은 직선거리로 보아 maxWalkOnlySeconds 안에 걸어갈 수도 있는지다.
func canWalkBetween(request PlanRequest) bool {
	meters := geo.DistanceMeters(request.Origin.Latitude, request.Origin.Longitude,
		request.Destination.Latitude, request.Destination.Longitude)
	return meters <= request.WalkSpeedMetersPerSecond*maxWalkOnlySeconds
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
			request.Depart = variant.depart
			request.Arrive = variant.arrive
			request.WalkReluctance = variant.walkReluctance
			results[i], errs[i] = p.OTP.Plan(ctx, request)
		}()
	}
	group.Wait()

	for i, variant := range variants {
		if errs[i] != nil && !errors.Is(errs[i], otp.ErrNoRoute) {
			return nil, nil, errs[i]
		}
		for _, itinerary := range results[i] {
			if variant.keep == nil || variant.keep(itinerary) {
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
