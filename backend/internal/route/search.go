package route

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// viaBoth 는 OTP의 via 탐색과 구간별 탐색을 함께 실행한다.
func (p *Planner) viaBoth(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	type result struct {
		itineraries []otp.Itinerary
		err         error
	}
	results := make(chan result, 2)
	go func() {
		itineraries, err := p.planSingle(ctx, request)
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

func lastVehicle(legs []otp.Leg) string {
	for i := len(legs) - 1; i >= 0; i-- {
		if legs[i].Mode != "WALK" {
			return legs[i].Mode
		}
	}
	return "WALK"
}

func firstVehicle(legs []otp.Leg) string {
	for _, leg := range legs {
		if leg.Mode != "WALK" {
			return leg.Mode
		}
	}
	return "WALK"
}

// planSingle 은 전체 수단, 지하철 전용, 버스 전용 탐색 결과를 합친다.
func (p *Planner) planSingle(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	base := p.singleRequest(request)
	merged, firstErr, err := p.planVariants(ctx, base, singleVariants(request, base))
	if err != nil {
		return nil, err
	}
	switch {
	case len(request.Via) > 0:
		// OTP via 후보는 경유지 사이에 구간을 나눌 수 없어 한도를 넘는 대여는 빼기만 한다(구간별 탐색이 나눈 후보를 낸다).
		merged = p.dropLongRentals(request, merged)
	case request.Arrive != nil:
		merged = p.dropLongRentals(request, merged) // 나누기는 출발 시각에서 앞으로 다시 탐색한다(arrive_by.go)
	default:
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
		First:                    DefaultFirst,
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
	exit := request.Arrive.Add(-time.Duration(StationExitSeconds) * time.Second)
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

// planSegmented 는 각 구간의 후보를 앞 구간 도착 시각에 이어 붙이는 빔 탐색이다.
func (p *Planner) planSegmented(ctx context.Context, request PlanRequest) ([]otp.Itinerary, error) {
	points := append(append([]Point{request.Origin}, request.Via...), request.Destination)
	beam := []partial{{}}
	for segment := 0; segment < len(points)-1; segment++ {
		results := make([][]partial, len(beam))
		errs := make([]error, len(beam))
		var group sync.WaitGroup
		for i, candidate := range beam {
			group.Add(1)
			go func() {
				defer group.Done()
				results[i], errs[i] = p.extend(ctx, request, points, segment, candidate)
			}()
		}
		group.Wait()

		var next []partial
		for i := range beam {
			if errs[i] != nil && !errors.Is(errs[i], otp.ErrNoRoute) {
				return nil, errs[i]
			}
			next = append(next, results[i]...)
		}
		if len(next) == 0 {
			return nil, fmt.Errorf("%w: 구간 %d", otp.ErrNoRoute, segment+1)
		}
		beam = prune(next)
	}
	return completeItineraries(beam), nil
}

func completeItineraries(beam []partial) []otp.Itinerary {
	out := make([]otp.Itinerary, 0, len(beam))
	for _, candidate := range beam {
		start, err := time.Parse(time.RFC3339, candidate.start)
		if err != nil {
			continue
		}
		out = append(out, otp.Itinerary{
			Start: candidate.start, End: candidate.endText, DurationSeconds: candidate.end.Sub(start).Seconds(),
			Transfers: candidate.transfers, WalkDistanceMeters: candidate.walk, Legs: candidate.legs,
		})
	}
	return out
}

func (p *Planner) extend(
	ctx context.Context,
	planRequest PlanRequest,
	points []Point,
	segment int,
	candidate partial,
) ([]partial, error) {
	request := p.segmentRequest(planRequest, points, segment, candidate)
	itineraries, err := p.OTP.Plan(ctx, request)
	if err != nil {
		return nil, err
	}
	itineraries = p.fitRentals(ctx, planRequest, points[segment], points[segment+1], request.Depart, itineraries)
	var out []partial
	for _, itinerary := range itineraries {
		if !satisfies(planRequest.Modes[segment], itinerary) {
			continue
		}
		end, err := time.Parse(time.RFC3339, itinerary.End)
		if err != nil {
			continue
		}
		out = append(out, appendSegment(candidate, itinerary, end, points[segment], segment, request.OriginStop != ""))
	}
	return out, nil
}

// segmentRequest 는 segment 번째 구간의 OTP 요청이다. 둘째 구간부터는 앞 구간 도착에 체류나 환승 여유를 더해 출발한다.
func (p *Planner) segmentRequest(planRequest PlanRequest, points []Point, segment int, candidate partial) otp.Request {
	request := otp.Request{
		Origin:                   otpCoordinate(points[segment]),
		Destination:              otpCoordinate(points[segment+1]),
		Modes:                    modesFor(planRequest.Modes[segment]),
		WalkSpeedMetersPerSecond: planRequest.WalkSpeedMetersPerSecond,
		BikeSpeedMetersPerSecond: planRequest.BikeSpeedMetersPerSecond,
		First:                    DefaultFirst,
	}
	if anchorsSegment(planRequest.Modes[segment]) {
		request.OriginStop = p.anchor(points[segment])
		request.DestinationStop = p.anchor(points[segment+1])
	}
	if segment == 0 {
		request.Depart = planRequest.Depart
		if request.OriginStop != "" && entersStation(planRequest.Origin) {
			request.Depart = entryDepart(planRequest.Depart, p.now())
		}
	} else {
		depart := candidate.end.Add(stayOf(points[segment]))
		if request.OriginStop != "" && points[segment].StayMinutes == 0 {
			depart = depart.Add(ViaTransferSeconds * time.Second)
		}
		request.Depart = &depart
	}
	return request
}

// appendSegment 는 candidate 뒤에 segment 번째 구간의 itinerary 를 이은 후보다. from 은 그 구간의 출발 지점,
// anchored 는 출발 지점을 역 ID 로 요청했는지다.
func appendSegment(
	candidate partial, itinerary otp.Itinerary, end time.Time, from Point, segment int, anchored bool,
) partial {
	next := partial{
		legs:      append(append([]otp.Leg(nil), candidate.legs...), itinerary.Legs...),
		start:     candidate.start,
		end:       end,
		endText:   itinerary.End,
		transfers: candidate.transfers + itinerary.Transfers,
		walk:      candidate.walk + itinerary.WalkDistanceMeters,
	}
	if next.start == "" {
		next.start = itinerary.Start
	}
	if stay := from.StayMinutes; segment > 0 && stay > 0 && len(candidate.legs) > 0 {
		arrive := &next.legs[len(candidate.legs)-1]
		arrive.StayVia, arrive.StaySeconds = segment, float64(stay*60)
	}
	if segment > 0 && anchored && from.StayMinutes == 0 && len(candidate.legs) > 0 {
		next.legs[len(candidate.legs)-1].ViaTransferSeconds = ViaTransferSeconds
	}
	if len(candidate.legs) > 0 && from.StayMinutes == 0 &&
		(lastVehicle(candidate.legs) != "WALK" || firstVehicle(itinerary.Legs) != "WALK") {
		next.transfers++
	}
	return next
}

type partial struct {
	legs      []otp.Leg
	start     string
	end       time.Time
	endText   string
	transfers int
	walk      float64
}

// prune 은 중복을 제거하고 도착 시각·환승·도보 거리에서 지배되지 않는 후보를 우선한다.
func prune(candidates []partial) []partial {
	best := map[string]int{}
	var unique []partial
	for _, candidate := range candidates {
		signature := legSignature(candidate.legs)
		if index, ok := best[signature]; ok {
			if candidate.end.Before(unique[index].end) {
				unique[index] = candidate
			}
			continue
		}
		best[signature] = len(unique)
		unique = append(unique, candidate)
	}
	sort.SliceStable(unique, func(i, j int) bool { return unique[i].end.Before(unique[j].end) })

	var out []partial
	taken := make([]bool, len(unique))
	for i, candidate := range unique {
		dominated := false
		for _, kept := range out {
			if kept.transfers <= candidate.transfers && kept.walk <= candidate.walk {
				dominated = true
				break
			}
		}
		if !dominated && len(out) < BeamWidth {
			out = append(out, candidate)
			taken[i] = true
		}
	}
	for i, candidate := range unique {
		if len(out) == BeamWidth {
			break
		}
		if !taken[i] {
			out = append(out, candidate)
		}
	}
	return out
}
