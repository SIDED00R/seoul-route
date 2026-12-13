package route

import (
	"math"
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// AnchorRadiusMeters 는 장소명과 같은 부모역을 찾는 반경이다.
const AnchorRadiusMeters = 1000

// anchor 는 장소명이 역이면 그 역의 gtfsId 를, 아니면 "" 를 돌려준다. 열차 안 출발지는 이름 대신 가장 가까운 역이다
// (on_board.go).
// 역 ID를 사용하면 OTP가 여정에 맞는 정차점을 고른다.
func (p *Planner) anchor(pt Point) string {
	if pt.OnBoard {
		return p.nearestStation(pt, OnBoardRadiusMeters)
	}
	base := stationBase(pt.Name)
	if base == "" {
		return ""
	}
	p.mu.RLock()
	stations := p.stations
	p.mu.RUnlock()
	bestID, bestD := "", math.Inf(1)
	for _, s := range stations {
		if s.Name != base {
			continue
		}
		if d := geo.DistanceMeters(pt.Lat, pt.Lon, s.Lat, s.Lon); d <= AnchorRadiusMeters && d < bestD {
			bestID, bestD = s.ID, d
		}
	}
	return bestID
}

// stationBase 는 카카오 장소명에서 역 기준명을 뽑는다. "서울역" → "서울", "강남역 2호선" → "강남",
// "서울역 공항철도" → "서울". 첫 낱말이 "역" 으로 끝나지 않으면(카페·편의점 등) "" 를 돌려준다.
func stationBase(name string) string {
	first := strings.Fields(strings.TrimSpace(name))
	if len(first) == 0 {
		return ""
	}
	w := first[0]
	if !strings.HasSuffix(w, "역") || len(w) <= len("역") {
		return ""
	}
	return strings.TrimSuffix(w, "역")
}
