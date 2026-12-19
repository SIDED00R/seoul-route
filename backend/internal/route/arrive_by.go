package route

import (
	"fmt"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 도착 시각 지정(PlanRequest.Arrive) 규칙.
//   - 경유지·구간 수단 고정이 없는 요청만 받는다(구간별 탐색·경유지 체류는 앞 구간 도착에 뒤 구간을 이어 붙인다).
//   - OTP 에 latestArrival 로 보낸다. 도착지가 역 ID 로 앵커링되면 승강장에서 내리는 후보(지하철 전용 변형과 전체 수단
//     변형의 지하철·철도 종착 후보)만 이탈시간(StationExitSeconds)만큼 앞당긴 시각으로 찾는다(search.go planSingle).
//   - 횡단보도 대기로 첫 탑승을 놓치면 재탐색 대신 넘친 만큼 일찍 출발한다(여정 Start 를 앞당긴다). 대중교통이 없는
//     여정은 대기 합만큼 일찍 출발하고 도착은 그대로다. 놓침은 addCrossingWaits 가 처음 찾은 것 하나만 보며, 그것이
//     대중교통을 탄 뒤의 도보(환승)면 그 여정을 뺀다.
//   - 따릉이 한도를 넘는 대여는 나누지 않고 뺀다(나누기는 출발 시각에서 앞으로 다시 탐색한다).
//   - 실시간 보정은 하지 않는다.
//   - 대기를 더한 도착이 지정 시각보다 늦은 여정은 뺀다. 남은 여정 중 같은 구간 열(legSig)이면 늦게 출발하는 여정을
//     남긴다.

// validateArrive 는 도착 시각 요청이 받을 수 있는 형태인지 본다.
func validateArrive(request PlanRequest, now time.Time) error {
	if request.Arrive == nil {
		return nil
	}
	if request.Depart != nil {
		return fmt.Errorf("%w: depart 와 arrive 는 하나만", ErrBadRequest)
	}
	if len(request.Via) > 0 {
		return fmt.Errorf("%w: 도착 시각 지정은 경유지 없이만", ErrBadRequest)
	}
	for _, mode := range request.Modes {
		if mode != ModeAny {
			return fmt.Errorf("%w: 도착 시각 지정은 구간 수단 고정 없이만", ErrBadRequest)
		}
	}
	if !request.Arrive.After(now) {
		return fmt.Errorf("%w: 도착 시각이 지났습니다", ErrBadRequest)
	}
	return nil
}

// applyArriveCrossings 는 도착 시각 요청의 후보마다 arriveCrossings 를 적용하고 뺄 여정을 뺀 목록을 돌려준다.
// replanAt·replanWait·endsBeforeWait 는 후보와 같은 순서다.
func applyArriveCrossings(itineraries []otp.Itinerary, replanAt []int, replanWait []float64,
	endsBeforeWait []string) []otp.Itinerary {
	out := itineraries[:0]
	for i := range itineraries {
		if arriveCrossings(&itineraries[i], replanAt[i], replanWait[i], endsBeforeWait[i]) {
			out = append(out, itineraries[i])
		}
	}
	return out
}

// arriveCrossings 는 addCrossingWaits 를 거친 도착 시각 요청 여정의 출발을 대기만큼 앞당긴다. k·waitSeconds 는
// addCrossingWaits 가 돌려준 탑승 직전 leg 와 대기 합, endBeforeWait 는 대기를 더하기 전 End. 뺄 여정이면 false.
func arriveCrossings(itinerary *otp.Itinerary, k int, waitSeconds float64, endBeforeWait string) bool {
	if !hasTransit(*itinerary) {
		itinerary.End = endBeforeWait
		itinerary.Start = shiftRFC3339(itinerary.Start, -itinerary.CrossingWaitSeconds)
		return true
	}
	if k < 0 {
		return true
	}
	for _, leg := range itinerary.Legs[:k] {
		if leg.TransitLeg {
			return false
		}
	}
	if slack, ok := slackSeconds(itinerary.Legs[k].End, itinerary.Legs[k+1].Start); ok {
		itinerary.Start = shiftRFC3339(itinerary.Start, -(waitSeconds - slack))
	}
	return true
}

// byArrival 은 도착(End)이 arrive 보다 늦지 않은 여정만 남긴다.
func byArrival(itineraries []otp.Itinerary, arrive time.Time) []otp.Itinerary {
	var kept []otp.Itinerary
	for _, itinerary := range itineraries {
		if end, err := time.Parse(time.RFC3339, itinerary.End); err == nil && !end.After(arrive) {
			kept = append(kept, itinerary)
		}
	}
	return kept
}

func shiftRFC3339(timestamp string, seconds float64) string {
	parsed, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return timestamp
	}
	return parsed.Add(time.Duration(seconds * float64(time.Second))).Format(time.RFC3339)
}
