package route

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 순위 페널티는 초기 제품값이며 실제 경로 선택 데이터가 쌓이면 재보정한다.
const (
	transferPenaltySeconds = 240.0
	rentalPenaltySeconds   = 300.0
	maxSlowerSeconds       = 1800.0
)

func sortByScore(itineraries []otp.Itinerary) {
	sort.SliceStable(itineraries, func(i, j int) bool { return score(itineraries[i]) < score(itineraries[j]) })
}

func setDepartIn(itineraries []otp.Itinerary, now time.Time) {
	for i := range itineraries {
		itineraries[i].DepartInSeconds = 0
		if start, err := time.Parse(time.RFC3339, itineraries[i].Start); err == nil && start.After(now) {
			itineraries[i].DepartInSeconds = start.Sub(now).Seconds()
		}
	}
}

// dropSlow 는 가장 빠른 여정보다 maxSlowerSeconds 넘게 느린 여정을 뺀다.
func dropSlow(itineraries []otp.Itinerary) []otp.Itinerary {
	limitSeconds := slowLimitSeconds(itineraries)
	kept := itineraries[:0:0]
	for _, itinerary := range itineraries {
		if totalSeconds(itinerary) <= limitSeconds {
			kept = append(kept, itinerary)
		}
	}
	return kept
}

func slowLimitSeconds(itineraries []otp.Itinerary) float64 {
	fastestSeconds := math.Inf(1)
	for _, itinerary := range itineraries {
		fastestSeconds = min(fastestSeconds, totalSeconds(itinerary))
	}
	return fastestSeconds + maxSlowerSeconds
}

func totalSeconds(itinerary otp.Itinerary) float64 {
	return itinerary.DepartInSeconds + itinerary.DurationSeconds
}

func score(itinerary otp.Itinerary) float64 {
	score := totalSeconds(itinerary) + transferPenaltySeconds*float64(itinerary.Transfers)
	for _, leg := range itinerary.Legs {
		if leg.RentedBike {
			return score + rentalPenaltySeconds
		}
	}
	return score
}

func legSignature(legs []otp.Leg) string {
	var signature strings.Builder
	for _, leg := range legs {
		signature.WriteString(leg.Mode + "|" + leg.Route + "|" + leg.FromName + "|" + leg.ToName + ";")
	}
	return signature.String()
}

// dedupe 는 구간 열(legSignature)이 같은 여정 중 하나만 남긴다: 먼저 도착하는 것, 도착이 같으면 늦게 출발하는 것.
// latest 면(도착 시각 요청) 늦게 출발하는 것.
func dedupe(itineraries []otp.Itinerary, latest bool) []otp.Itinerary {
	seen := map[string]int{}
	var out []otp.Itinerary
	for _, itinerary := range itineraries {
		signature := legSignature(itinerary.Legs)
		if index, ok := seen[signature]; ok {
			kept := out[index]
			better := itinerary.End < kept.End || itinerary.End == kept.End && itinerary.Start > kept.Start
			if latest {
				better = itinerary.Start > kept.Start
			}
			if better {
				out[index] = itinerary
			}
			continue
		}
		seen[signature] = len(out)
		out = append(out, itinerary)
	}
	return out
}
