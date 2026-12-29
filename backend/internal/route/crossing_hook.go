package route

import (
	"context"
	"sync"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// Crossings 는 폴리라인이 건너는 횡단보도를 지나는 순서로 찾는다(crossing.Index).
type Crossings interface {
	Find(polyline string) []crossing.Crossing
}

func walksOrBikes(leg otp.Leg) bool { return leg.Mode == "WALK" || leg.Mode == "BICYCLE" }

// addLegCrossings 는 leg 에 건너는 횡단보도 수·신호 대기·안내 단계를 넣고 더한 대기(초)를 돌려준다. 이미 넣은 leg 와 역 안
// 환승 통로(InStation, 경로선이 지상 횡단보도 위를 지나도 건너지 않는다)는 그대로 둔다.
func addLegCrossings(leg *otp.Leg, crossings Crossings, waitSecondsPerCrossing float64) float64 {
	if leg.Crossings > 0 || leg.InStation {
		return 0
	}
	found := leg.AboveGround(crossings.Find(leg.Polyline))
	waitSeconds := float64(crossing.CountSignalized(found)) * waitSecondsPerCrossing
	leg.Crossings, leg.CrossingWaitSeconds = len(found), waitSeconds
	leg.DurationSeconds += waitSeconds
	leg.AddCrosswalkSteps(found)
	return waitSeconds
}

// addCrossingWaits 는 도보·자전거 leg 마다 신호 횡단보도 기대 대기를 leg 와 여정의 소요에 더하고, 대기 때문에 놓치는 첫
// 탑승의 직전 leg 인덱스(없으면 −1)와 그 탑승 앞에 이어진 도보·자전거 leg 의 대기 합을 돌려준다. leg 의 Start·End 는
// 바꾸지 않고, 여정 End 는 마지막 대중교통 leg 뒤(대중교통이 없으면 전 구간)의 대기만큼 늦춘다.
func addCrossingWaits(itinerary *otp.Itinerary, crossings Crossings, waitSecondsPerCrossing float64) (int, float64) {
	missedLegIndex, missedWaitSeconds, waitSeconds := -1, 0.0, 0.0
	lastTransit := -1
	for i, leg := range itinerary.Legs {
		if leg.TransitLeg {
			lastTransit = i
		}
	}
	for i := range itinerary.Legs {
		leg := &itinerary.Legs[i]
		if !walksOrBikes(*leg) {
			waitSeconds = 0
			continue
		}
		legWaitSeconds := addLegCrossings(leg, crossings, waitSecondsPerCrossing)
		itinerary.DurationSeconds += legWaitSeconds
		itinerary.CrossingWaitSeconds += legWaitSeconds
		if i > lastTransit && legWaitSeconds > 0 {
			if end, err := time.Parse(time.RFC3339, itinerary.End); err == nil {
				itinerary.End = end.Add(time.Duration(legWaitSeconds * float64(time.Second))).Format(time.RFC3339)
			}
		}
		waitSeconds += leg.CrossingWaitSeconds
		if i == len(itinerary.Legs)-1 || missedLegIndex >= 0 || waitSeconds == 0 || !itinerary.Legs[i+1].TransitLeg {
			continue
		}
		boardingSlackSeconds, ok := slackSeconds(leg.End, itinerary.Legs[i+1].Start)
		if ok && waitSeconds > boardingSlackSeconds {
			missedLegIndex, missedWaitSeconds = i, waitSeconds
		}
	}
	return missedLegIndex, missedWaitSeconds
}

func slackSeconds(walkEnd, boardStart string) (float64, bool) {
	end, errEnd := time.Parse(time.RFC3339, walkEnd)
	start, errStart := time.Parse(time.RFC3339, boardStart)
	if errEnd != nil || errStart != nil {
		return 0, false
	}
	return start.Sub(end).Seconds(), true
}

// departEarlier 는 대기 때문에 첫 탑승을 놓치는 여정의 출발과 탑승 앞 구간 시각을 모자란 만큼 앞당긴다. 놓치는 탑승이
// 환승이거나 앞당긴 출발이 earliest 보다 이르면 그대로 두고 false 를 돌려준다.
// k·waitSeconds 는 addCrossingWaits 가 돌려준 탑승 직전 leg 와 대기 합이다.
func departEarlier(itinerary *otp.Itinerary, k int, waitSeconds float64, earliest time.Time) bool {
	if k < 0 || hasTransit(otp.Itinerary{Legs: itinerary.Legs[:k]}) {
		return false
	}
	boardingSlackSeconds, ok := slackSeconds(itinerary.Legs[k].End, itinerary.Legs[k+1].Start)
	start, err := time.Parse(time.RFC3339, itinerary.Start)
	shortSeconds := waitSeconds - boardingSlackSeconds
	if !ok || err != nil || start.Add(-time.Duration(shortSeconds*float64(time.Second))).Before(earliest) {
		return false
	}
	itinerary.Start = shiftRFC3339(itinerary.Start, -shortSeconds)
	itinerary.DepartInSeconds = max(0, itinerary.DepartInSeconds-shortSeconds)
	for i := range itinerary.Legs[:k+1] {
		leg := &itinerary.Legs[i]
		leg.Start, leg.End = shiftRFC3339(leg.Start, -shortSeconds), shiftRFC3339(leg.End, -shortSeconds)
	}
	return true
}

// applyCrossings 는 전 후보에 대기를 더하고, 첫 탑승을 놓치는 후보는 요청 시각 안에서 일찍 출발시킨다. 그래도 탑승을
// 놓치는 후보(일찍 출발해도 환승을 놓치는 것 포함)는 놓친 지점부터 다시 찾은 것으로 바꾼다(실패하면 그대로 둔다). 다시 찾은
// 결과가 다른 후보의 열등 복제면 뺀다. destinationAnchored 는 applyStationSlack 에 준 값과 같아야 한다.
func (p *Planner) applyCrossings(ctx context.Context, itineraries []otp.Itinerary, request PlanRequest,
	waitSecondsPerCrossing float64, destinationAnchored bool) []otp.Itinerary {
	replanAt := make([]int, len(itineraries))
	replanWaitSeconds := make([]float64, len(itineraries))
	endsBeforeWait := make([]string, len(itineraries))
	for i := range itineraries {
		endsBeforeWait[i] = itineraries[i].End
		replanAt[i], replanWaitSeconds[i] = addCrossingWaits(&itineraries[i], p.Crossings, waitSecondsPerCrossing)
	}
	if request.Arrive != nil { // 재탐색 대신 일찍 출발한다(arrive_by.go)
		return applyArriveCrossings(itineraries, p.Crossings, waitSecondsPerCrossing, replanAt, replanWaitSeconds,
			endsBeforeWait)
	}
	if len(request.Via) > 0 { // replanFrom 은 목적지로 바로 가므로 경유지 요청에는 쓰지 못한다
		return itineraries
	}
	earliest := p.now()
	if request.Depart != nil {
		earliest = *request.Depart
	}
	for i := range itineraries {
		if departEarlier(&itineraries[i], replanAt[i], replanWaitSeconds[i], earliest) {
			replanAt[i], replanWaitSeconds[i] = addCrossingWaits(&itineraries[i], p.Crossings, waitSecondsPerCrossing)
		}
	}
	var group sync.WaitGroup
	for i := range itineraries {
		if replanAt[i] < 0 {
			continue
		}
		group.Add(1)
		go func() { // 후보마다 제 자리(i)만 읽고 쓴다
			defer group.Done()
			if tail, ok := p.replanFrom(ctx, itineraries[i], replanAt[i], replanWaitSeconds[i], request,
				waitSecondsPerCrossing, destinationAnchored); ok {
				itineraries[i] = tail
			}
		}()
	}
	group.Wait()
	return dropInferiorReplans(itineraries, replanAt)
}

// dropInferiorReplans 는 재탐색 후보 중 탑승을 놓치지 않는 후보와 같은 노선을 같은 정류장에서 타고도 더 일찍 도착하지 않는
// 것을 빼고, 남은 것 중 같은 노선을 같은 정류장에서 같은 방향으로 타는 것끼리는 점수가 가장 좋은 하나만 남긴다. replanAt 은
// 놓치는 탑승의 직전 leg 인덱스(놓치지 않으면 −1)다.
func dropInferiorReplans(itineraries []otp.Itinerary, replanAt []int) []otp.Itinerary {
	keptEnd := map[string]string{} // 대중교통 열 → 그렇게 타며 탑승을 놓치지 않는 후보의 가장 이른 도착
	for i, itinerary := range itineraries {
		// 최소 환승과 최소 도보는 따릉이 없는 여정에서 고르므로, 따릉이가 섞인 후보 때문에 그런 여정이 빠지면 안 된다.
		if itinerary.Replanned || replanAt[i] >= 0 || len(rentalRuns(itinerary.Legs)) > 0 {
			continue
		}
		signature := transitSignature(itinerary.Legs)
		if end, ok := keptEnd[signature]; !ok || itinerary.End < end {
			keptEnd[signature] = itinerary.End
		}
	}
	bestReplan := map[string]int{} // 대중교통 열+다음 정차역 → 그렇게 타는 재탐색 후보 중 점수가 가장 좋은 것의 out 인덱스
	out := itineraries[:0]
	for _, itinerary := range itineraries {
		if itinerary.Replanned {
			signature := transitSignature(itinerary.Legs)
			if end, ok := keptEnd[signature]; ok && itinerary.End >= end {
				continue
			}
			directionKey := signature + nextStops(itinerary.Legs)
			if j, ok := bestReplan[directionKey]; ok {
				if score(itinerary) < score(out[j]) {
					out[j] = itinerary
				}
				continue
			}
			bestReplan[directionKey] = len(out)
		}
		out = append(out, itinerary)
	}
	return out
}

// transitSignature 는 대중교통 leg 만의 서명(노선·탑승 정류장). 도보를 더 돌더라도 같은 차를 타면 같다.
func transitSignature(legs []otp.Leg) string {
	signature := ""
	for _, leg := range legs {
		if leg.TransitLeg {
			signature += leg.Route + "@" + leg.FromStopID + ";"
		}
	}
	return signature
}

// nextStops 는 대중교통 leg 마다 탑승 뒤 첫 정차역(NextStop)을 이은 것. 같은 역·같은 노선이라도 방향(순환선 내선·외선)이
// 다르면 다르다.
func nextStops(legs []otp.Leg) string {
	signature := ""
	for _, leg := range legs {
		if leg.TransitLeg {
			signature += leg.NextStop + ";"
		}
	}
	return signature
}

// replanFrom 은 leg k(탑승 직전 도보·자전거)까지를 살리고, 그 도착 지점에서 누적 대기(waitSeconds)만큼 늦은 시각에
// 목적지까지 다시 탐색해 이어 붙인다.
func (p *Planner) replanFrom(ctx context.Context, itinerary otp.Itinerary, k int, waitSeconds float64,
	planRequest PlanRequest, waitSecondsPerCrossing float64, destinationAnchored bool) (otp.Itinerary, bool) {
	walk := itinerary.Legs[k]
	end, err := time.Parse(time.RFC3339, walk.End)
	if err != nil {
		return itinerary, false
	}
	depart := end.Add(time.Duration(waitSeconds * float64(time.Second)))
	// 도보로 접근하는 대중교통만 찾는다. 출발은 놓친 탑승 정류장 ID(있으면)다.
	request := otp.Request{
		Origin:                   otp.Coordinate{Latitude: walk.ToLatitude, Longitude: walk.ToLongitude},
		OriginStop:               itinerary.Legs[k+1].FromStopID,
		Destination:              otpCoordinate(planRequest.Destination),
		DestinationStop:          p.anchor(planRequest.Destination),
		Modes:                    modesFor(replanMode(itinerary)),
		WalkSpeedMetersPerSecond: planRequest.WalkSpeedMetersPerSecond,
		BikeSpeedMetersPerSecond: planRequest.BikeSpeedMetersPerSecond,
		Depart:                   &depart,
		First:                    defaultFirst,
	}
	candidates, err := p.OTP.Plan(ctx, request)
	if err != nil || len(candidates) == 0 {
		return itinerary, false
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.End < best.End {
			best = candidate
		}
	}
	// 뒤 구간 도보 leg 의 대기도 더한다(재탐색은 다시 하지 않는다).
	addCrossingWaits(&best, p.Crossings, waitSecondsPerCrossing)
	return joinReplanned(itinerary, k, best, destinationAnchored), true
}

// replanMode 는 버스만이나 지하철만 타는 여정이면 그 수단, 섞어 타면 대중교통 전체다. 모든 수단에서 가장 일찍 도착하는
// 것을 고르면 환승이 늘어 최소 환승 후보를 잃을 수 있다.
func replanMode(itinerary otp.Itinerary) SegmentMode {
	switch {
	case ridesOnly("BUS", itinerary):
		return ModeBus
	case ridesOnly("SUBWAY", itinerary):
		return ModeSubway
	default:
		return ModeTransit
	}
}

// ridesOnly 는 걷기 말고는 mode 만 쓰는 여정인지다.
func ridesOnly(mode string, itinerary otp.Itinerary) bool {
	rides := false
	for _, leg := range itinerary.Legs {
		if leg.Mode != "WALK" && leg.Mode != mode {
			return false
		}
		rides = rides || leg.Mode == mode
	}
	return rides
}

// joinReplanned 는 itinerary 의 leg k 까지에 재탐색 결과 best 를 이어 붙이고 도착 시각·소요·대기·도보 거리·환승을 다시 센다.
func joinReplanned(itinerary otp.Itinerary, k int, best otp.Itinerary, destinationAnchored bool) otp.Itinerary {
	out := itinerary
	out.Legs = append(append([]otp.Leg(nil), itinerary.Legs[:k+1]...), best.Legs...)
	out.End = best.End
	// best.End 가 applyStationSlack 이 늦춰 둔 도착을 덮었으므로 이탈시간을 다시 더한다.
	if destinationAnchored && alightsStationLast(best) {
		if end, err := time.Parse(time.RFC3339, best.End); err == nil {
			out.End = end.Add(time.Duration(stationExitSeconds) * time.Second).Format(time.RFC3339)
		}
	}
	if start, err := time.Parse(time.RFC3339, itinerary.Start); err == nil {
		if end, err := time.Parse(time.RFC3339, out.End); err == nil {
			out.DurationSeconds = end.Sub(start).Seconds()
		}
	}
	out.CrossingWaitSeconds, out.WalkDistanceMeters, out.Transfers = 0, 0, -1
	for _, leg := range out.Legs {
		out.CrossingWaitSeconds += leg.CrossingWaitSeconds
		if leg.Mode == "WALK" {
			out.WalkDistanceMeters += leg.DistanceMeters
		}
		if leg.TransitLeg {
			out.Transfers++
		}
	}
	if out.Transfers < 0 {
		out.Transfers = 0
	}
	out.Replanned = true
	return out
}
