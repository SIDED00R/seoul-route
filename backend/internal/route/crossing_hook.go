package route

import (
	"context"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 신호 횡단보도 대기(crossing.Index)를 후보에 반영하는 규칙.
//   - 도보·자전거 leg 마다 폴리라인이 지나는 신호 횡단보도 수 × 기대 대기(crossing.ExpectedWaitSeconds)를 그 leg 와 여정의
//     Duration 에 더한다. leg 의 Start/End 문자열은 OTP 시간표 값 그대로 둔다. 여정 End 는 마지막 대중교통 leg
//     뒤(대중교통이 없으면 전 구간)의 도보·자전거 대기만큼 늦춘다.
//   - 탑승 직전까지 이어진 도보·자전거 leg 들(따릉이 접근은 도보+자전거+도보)의 대기 합이 여유(탑승 출발 − 마지막 leg 끝)를
//     넘기면 그 탑승을 놓친다. 그 지점에서 늦어진 시각으로 한 번 다시 탐색해 뒤 구간을 갈아 끼운다(Replanned).
//     탑승을 놓치는 후보 중 점수순 상위 ReplanMax 개에만 하고, 재탐색이 실패하면 후보를 그대로 둔다.
//   - 경유지(Via) 요청은 재탐색하지 않는다. 대기 가산은 그대로 한다.
//   - 갈아 끼운 뒤 구간의 도보 leg 에도 대기를 더하되 재탐색은 다시 하지 않는다(1회).
//   - 재탐색은 놓친 탑승 정류장(역 ID)에서 시작한다.
//   - 도착지가 역 ID 로 앵커링됐고 재탐색 결과가 승강장에서 내리는 지하철·철도로 끝나면 이탈 시간(StationExitSeconds)을
//     다시 붙인다 — tail 의 End 가 applyStationSlack 이 붙인 값을 덮어쓴다.
//   - 재탐색 결과의 대중교통 열(노선·탑승 정류장)이 탑승을 놓치지 않는 다른 후보와 같으면 버린다(열등 복제).
//   - 서로 다른 원래 후보가 재탐색 뒤 같은 대중교통 열·같은 다음 정차역이 되면 점수(score)가 가장 좋은 하나만 남긴다.
//     같은 역·같은 노선이라도 다음 정차역이 다르면(순환선 내선·외선) 둘 다 남긴다.
//   - 역 안 환승 통로 도보(Leg.InStation: 양끝이 같은 부모역의 정류장이고 역 출입구를 지나지 않는다)는 횡단보도를 세지
//     않는다.
const ReplanMax = 3

// Crossings 는 폴리라인이 지나는 신호 횡단보도 수를 센다(crossing.Index).
type Crossings interface {
	Count(polyline string) int
}

func walksOrBikes(leg otp.Leg) bool { return leg.Mode == "WALK" || leg.Mode == "BICYCLE" }

// addCrossingWaits 는 여정의 도보·자전거 leg 에 대기를 더하고, 재탐색이 필요한 leg 인덱스(탑승 직전 leg, 없으면 −1)와
// 그 탑승 앞에 연속된 도보·자전거 leg 들의 대기 합을 돌려준다.
func addCrossingWaits(itinerary *otp.Itinerary, crossings Crossings, waitSecondsPerCrossing float64) (int, float64) {
	needReplan, needWait, waitSeconds := -1, 0.0, 0.0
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
		if leg.Crossings == 0 && !leg.InStation {
			if count := crossings.Count(leg.Polyline); count > 0 {
				wait := float64(count) * waitSecondsPerCrossing
				leg.Crossings, leg.CrossingWaitSeconds = count, wait
				leg.DurationSeconds += wait
				itinerary.DurationSeconds += wait
				itinerary.CrossingWaitSeconds += wait
				if i > lastTransit {
					if end, err := time.Parse(time.RFC3339, itinerary.End); err == nil {
						itinerary.End = end.Add(time.Duration(wait * float64(time.Second))).Format(time.RFC3339)
					}
				}
			}
		}
		waitSeconds += leg.CrossingWaitSeconds
		if i == len(itinerary.Legs)-1 || needReplan >= 0 || waitSeconds == 0 || !itinerary.Legs[i+1].TransitLeg {
			continue
		}
		if slack, ok := slackSeconds(leg.End, itinerary.Legs[i+1].Start); ok && waitSeconds > slack {
			needReplan, needWait = i, waitSeconds
		}
	}
	return needReplan, needWait
}

func slackSeconds(walkEnd, boardStart string) (float64, bool) {
	end, err1 := time.Parse(time.RFC3339, walkEnd)
	start, err2 := time.Parse(time.RFC3339, boardStart)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return start.Sub(end).Seconds(), true
}

// applyCrossings 는 전 후보에 대기를 더하고, 탑승을 놓치는 후보 중 점수순 상위 ReplanMax 개를 다시 탐색한다.
// 재탐색 결과가 다른 후보의 열등 복제면 뺀 목록을 돌려준다. destinationAnchored 는 Plan 이 applyStationSlack 에 준 값과
// 같다.
func (p *Planner) applyCrossings(ctx context.Context, itineraries []otp.Itinerary, request PlanRequest,
	waitSecondsPerCrossing float64, destinationAnchored bool) []otp.Itinerary {
	replanAt := make([]int, len(itineraries))
	replanWait := make([]float64, len(itineraries))
	end0 := make([]string, len(itineraries))
	for i := range itineraries {
		end0[i] = itineraries[i].End
		replanAt[i], replanWait[i] = addCrossingWaits(&itineraries[i], p.Crossings, waitSecondsPerCrossing)
	}
	if request.Arrive != nil { // 재탐색 대신 일찍 출발한다(arrive_by.go)
		out := itineraries[:0]
		for i := range itineraries {
			if arriveCrossings(&itineraries[i], replanAt[i], replanWait[i], end0[i]) {
				out = append(out, itineraries[i])
			}
		}
		return out
	}
	if len(request.Via) > 0 {
		return itineraries
	}
	// 재탐색 대상은 탑승을 놓치는 후보 중 점수순 상위 ReplanMax. 정렬은 하지 않고(호출자가 나중에 rank) 상위 인덱스만 고른다.
	order := make([]int, len(itineraries))
	for i := range order {
		order[i] = i
	}
	sortIndexByScore(itineraries, order)
	done := 0
	for _, i := range order {
		if done >= ReplanMax {
			break
		}
		if replanAt[i] < 0 {
			continue
		}
		done++
		if tail, ok := p.replanFrom(ctx, itineraries[i], replanAt[i], replanWait[i], request, waitSecondsPerCrossing,
			destinationAnchored); ok {
			itineraries[i] = tail
		}
	}
	return dropInferiorReplans(itineraries, replanAt)
}

// dropInferiorReplans 는 재탐색 후보 중, 탑승을 놓치지 않는 후보와 같은 차를 타는 것과 같은 차·같은 방향의 재탐색 후보
// 가운데 점수가 가장 좋은 것이 아닌 것을 뺀다. replanAt 은 addCrossingWaits 가 돌려준 재탐색 leg 인덱스다.
func dropInferiorReplans(itineraries []otp.Itinerary, replanAt []int) []otp.Itinerary {
	kept := map[string]bool{}
	bestReplan := map[string]int{} // 대중교통 열+다음 정차역 → 그렇게 타는 재탐색 후보 중 점수가 가장 좋은 인덱스
	for i, itinerary := range itineraries {
		signature := transitSignature(itinerary.Legs)
		if !itinerary.Replanned {
			if replanAt[i] < 0 {
				kept[signature] = true
			}
			continue
		}
		directionKey := signature + nextStops(itinerary.Legs)
		if j, ok := bestReplan[directionKey]; !ok || score(itinerary) < score(itineraries[j]) {
			bestReplan[directionKey] = i
		}
	}
	out := itineraries[:0]
	for i, itinerary := range itineraries {
		signature := transitSignature(itinerary.Legs)
		if itinerary.Replanned && (kept[signature] || bestReplan[signature+nextStops(itinerary.Legs)] != i) {
			continue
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

// nextStops 는 대중교통 leg 마다 탑승 뒤 첫 정차역(NextStop)을 이은 것. 같은 역·같은 노선이라도 방향이 다르면 다르다.
func nextStops(legs []otp.Leg) string {
	signature := ""
	for _, leg := range legs {
		if leg.TransitLeg {
			signature += leg.NextStop + ";"
		}
	}
	return signature
}

// replanFrom 은 leg k(탑승 직전 도보) 까지를 살리고, 그 도착 지점에서 누적 대기(wait)만큼 늦은 시각에 목적지까지
// 다시 탐색해 이어 붙인다.
func (p *Planner) replanFrom(ctx context.Context, itinerary otp.Itinerary, k int, wait float64, planRequest PlanRequest,
	waitSecondsPerCrossing float64, destinationAnchored bool) (otp.Itinerary, bool) {
	walk := itinerary.Legs[k]
	end, err := time.Parse(time.RFC3339, walk.End)
	if err != nil {
		return itinerary, false
	}
	depart := end.Add(time.Duration(wait * float64(time.Second)))
	// 재탐색 구간은 도보 접근 + 대중교통만.
	// 출발은 놓친 탑승 정류장 ID(있으면)로.
	request := otp.Request{
		Origin:                   otp.Coordinate{Latitude: walk.ToLatitude, Longitude: walk.ToLongitude},
		OriginStop:               itinerary.Legs[k+1].FromStopID,
		Destination:              otpCoordinate(planRequest.Destination),
		DestinationStop:          p.anchor(planRequest.Destination),
		Modes:                    modesFor(ModeTransit),
		WalkSpeedMetersPerSecond: planRequest.WalkSpeedMetersPerSecond,
		BikeSpeedMetersPerSecond: planRequest.BikeSpeedMetersPerSecond,
		Depart:                   &depart,
		First:                    DefaultFirst,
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

// joinReplanned 는 itinerary 의 leg k 까지에 재탐색 결과 best 를 이어 붙이고 도착 시각·소요·대기·도보 거리·환승을 다시 센다.
func joinReplanned(itinerary otp.Itinerary, k int, best otp.Itinerary, destinationAnchored bool) otp.Itinerary {
	out := itinerary
	out.Legs = append(append([]otp.Leg(nil), itinerary.Legs[:k+1]...), best.Legs...)
	out.End = best.End
	if destinationAnchored && alightsStationLast(best) {
		if end, err := time.Parse(time.RFC3339, best.End); err == nil {
			out.End = end.Add(time.Duration(StationExitSeconds) * time.Second).Format(time.RFC3339)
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

func sortIndexByScore(itineraries []otp.Itinerary, index []int) {
	for i := 1; i < len(index); i++ {
		for j := i; j > 0 && score(itineraries[index[j]]) < score(itineraries[index[j-1]]); j-- {
			index[j], index[j-1] = index[j-1], index[j]
		}
	}
}
