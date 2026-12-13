package route

import (
	"sort"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 순위 페널티는 초기 제품값이며 실제 경로 선택 데이터가 쌓이면 재보정한다.
const (
	TransferPenaltySeconds = 240.0
	RentalPenaltySeconds   = 300.0
	MaxSlowerSeconds       = 1800.0
)

func sortByScore(its []otp.Itinerary) {
	sort.SliceStable(its, func(i, j int) bool { return score(its[i]) < score(its[j]) })
}

func setDepartIn(its []otp.Itinerary, depart *time.Time, now time.Time) {
	for i := range its {
		its[i].DepartInSeconds = 0
		if depart != nil {
			continue
		}
		if start, err := time.Parse(time.RFC3339, its[i].Start); err == nil && start.After(now) {
			its[i].DepartInSeconds = start.Sub(now).Seconds()
		}
	}
}

func rank(its []otp.Itinerary) []otp.Itinerary {
	if len(its) == 0 {
		return its
	}
	best := total(its[0])
	for _, it := range its[1:] {
		if total(it) < best {
			best = total(it)
		}
	}
	kept := its[:0:0]
	for _, it := range its {
		if total(it) <= best+MaxSlowerSeconds {
			kept = append(kept, it)
		}
	}
	sortByScore(kept)
	return kept
}

func total(it otp.Itinerary) float64 { return it.DepartInSeconds + it.DurationSeconds }

func score(it otp.Itinerary) float64 {
	score := total(it) + TransferPenaltySeconds*float64(it.Transfers)
	for _, leg := range it.Legs {
		if leg.RentedBike {
			return score + RentalPenaltySeconds
		}
	}
	return score
}

func legSig(legs []otp.Leg) string {
	var signature strings.Builder
	for _, leg := range legs {
		signature.WriteString(leg.Mode + "|" + leg.Route + "|" + leg.FromName + "|" + leg.ToName + ";")
	}
	return signature.String()
}

// dedupe 는 구간 열(legSig)이 같은 여정 중 하나만 남긴다: 먼저 출발하는 것, latest 면(도착 시각 요청) 늦게 출발하는 것.
func dedupe(its []otp.Itinerary, latest bool) []otp.Itinerary {
	seen := map[string]int{}
	var out []otp.Itinerary
	for _, it := range its {
		sig := legSig(it.Legs)
		if index, ok := seen[sig]; ok {
			if latest && it.Start > out[index].Start || !latest && it.Start < out[index].Start {
				out[index] = it
			}
			continue
		}
		seen[sig] = len(out)
		out = append(out, it)
	}
	return out
}
