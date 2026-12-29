package route

import (
	"fmt"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// validateArrive 는 도착 시각 요청이 받을 수 있는 형태인지 본다. 구간별 탐색은 앞 구간 도착에 뒤 구간을 이어 붙이므로
// 경유지·구간 수단 고정과 함께 쓰지 못한다.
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
// replanAt·replanWaitSeconds·endsBeforeWait 는 후보와 같은 순서다.
func applyArriveCrossings(itineraries []otp.Itinerary, crossings Crossings, waitSecondsPerCrossing float64,
	replanAt []int, replanWaitSeconds []float64, endsBeforeWait []string) []otp.Itinerary {
	out := itineraries[:0]
	for i := range itineraries {
		if !arriveCrossings(&itineraries[i], replanAt[i], replanWaitSeconds[i], endsBeforeWait[i]) {
			continue
		}
		// addCrossingWaits 는 처음 놓치는 탑승만 알려 주므로, 앞당긴 뒤에 다시 보고 환승도 놓치면 뺀다.
		if missed, _ := addCrossingWaits(&itineraries[i], crossings, waitSecondsPerCrossing); missed >= 0 {
			continue
		}
		out = append(out, itineraries[i])
	}
	return out
}

// arriveCrossings 는 addCrossingWaits 를 거친 도착 시각 요청 여정을 다시 찾는 대신 대기 때문에 모자란 만큼 일찍 출발시킨다.
// k·waitSeconds 는 addCrossingWaits 가 돌려준 탑승 직전 leg 와 대기 합, endBeforeWait 는 대기를 더하기 전 End 다.
// 놓치는 탑승이 환승이면(그 앞에 대중교통이 있으면) false 를 돌려주고, 그 여정은 뺀다.
func arriveCrossings(itinerary *otp.Itinerary, k int, waitSeconds float64, endBeforeWait string) bool {
	if !hasTransit(*itinerary) {
		itinerary.End = endBeforeWait
		itinerary.Start = shiftRFC3339(itinerary.Start, -itinerary.CrossingWaitSeconds)
		return true
	}
	if k < 0 {
		return true
	}
	return departEarlier(itinerary, k, waitSeconds, time.Time{})
}

// byArrival 은 earliest 보다 일찍 떠나야 하거나 arrive 보다 늦게 도착하는 여정을 뺀다.
func byArrival(itineraries []otp.Itinerary, earliest, arrive time.Time) []otp.Itinerary {
	var kept []otp.Itinerary
	for _, itinerary := range itineraries {
		start, startErr := time.Parse(time.RFC3339, itinerary.Start)
		end, endErr := time.Parse(time.RFC3339, itinerary.End)
		if startErr == nil && endErr == nil && !start.Before(earliest) && !end.After(arrive) {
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
