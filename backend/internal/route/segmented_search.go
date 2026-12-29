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

// beamWidth 는 구간마다 다음 구간으로 넘기는 후보 수다. 구간별 탐색 결과의 후보 수도 이 값을 넘지 않는다.
const beamWidth = 8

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
			Transfers: candidate.transfers, WalkDistanceMeters: candidate.walkDistanceMeters, Legs: candidate.legs,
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
		if len(candidate.legs) > 0 && points[segment].StayMinutes == 0 &&
			!p.addViaPassage(candidate.legs[len(candidate.legs)-1], &itinerary) {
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
		Modes:                    p.modesBetween(planRequest.Modes[segment], points[segment], points[segment+1]),
		WalkSpeedMetersPerSecond: planRequest.WalkSpeedMetersPerSecond,
		BikeSpeedMetersPerSecond: planRequest.BikeSpeedMetersPerSecond,
		First:                    defaultFirst,
	}
	if anchorsSegment(planRequest.Modes[segment]) {
		request.OriginStop = p.anchor(points[segment])
		request.DestinationStop = p.anchor(points[segment+1])
	}
	if segment == 0 {
		request.Depart = p.originDepart(planRequest, planRequest.Modes[0])
	} else {
		depart := candidate.end.Add(stayOf(points[segment]))
		if request.OriginStop != "" && points[segment].StayMinutes == 0 {
			depart = depart.Add(viaTransferSeconds * time.Second)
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
		legs:               append(append([]otp.Leg(nil), candidate.legs...), itinerary.Legs...),
		start:              candidate.start,
		end:                end,
		endText:            itinerary.End,
		transfers:          candidate.transfers + itinerary.Transfers,
		walkDistanceMeters: candidate.walkDistanceMeters + itinerary.WalkDistanceMeters,
	}
	if next.start == "" {
		next.start = itinerary.Start
	}
	if stay := from.StayMinutes; segment > 0 && stay > 0 && len(candidate.legs) > 0 {
		arrive := &next.legs[len(candidate.legs)-1]
		arrive.StayVia, arrive.StaySeconds = from.number, float64(stay*60)
	}
	if segment > 0 && anchored && from.StayMinutes == 0 && len(candidate.legs) > 0 && !itinerary.Legs[0].InStation {
		next.legs[len(candidate.legs)-1].ViaTransferSeconds = viaTransferSeconds
	}
	if len(candidate.legs) > 0 && from.StayMinutes == 0 &&
		(lastVehicle(candidate.legs) != "WALK" || firstVehicle(itinerary.Legs) != "WALK") {
		next.transfers++
	}
	return next
}

type partial struct {
	legs               []otp.Leg
	start              string
	end                time.Time
	endText            string
	transfers          int
	walkDistanceMeters float64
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
			if kept.transfers <= candidate.transfers && kept.walkDistanceMeters <= candidate.walkDistanceMeters {
				dominated = true
				break
			}
		}
		if !dominated && len(out) < beamWidth {
			out = append(out, candidate)
			taken[i] = true
		}
	}
	for i, candidate := range unique {
		if len(out) == beamWidth {
			break
		}
		if !taken[i] {
			out = append(out, candidate)
		}
	}
	return out
}
