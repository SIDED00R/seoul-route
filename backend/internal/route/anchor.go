package route

import (
	"math"
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// anchorRadiusMeters 는 장소명과 같은 부모역을 찾는 반경이다.
const anchorRadiusMeters = 1000

// anchor 는 장소명이 역이면 그 역의 gtfsId 를, 아니면 "" 를 돌려준다. 열차 안 출발지는 이름과 상관없이 onBoardRadiusMeters
// 안의 가장 가까운 역이다. 역 ID를 사용하면 OTP가 여정에 맞는 정차점을 고른다.
func (p *Planner) anchor(point Point) string {
	if point.OnBoard {
		station, _, _ := p.NearestStation(point.Latitude, point.Longitude)
		return station.ID
	}
	base := stationBase(point.Name)
	if base == "" {
		return ""
	}
	p.mutex.RLock()
	stations := p.stations
	p.mutex.RUnlock()
	bestID, bestMeters := "", math.Inf(1)
	for _, station := range stations {
		if station.Name != base {
			continue
		}
		meters := geo.DistanceMeters(point.Latitude, point.Longitude, station.Latitude, station.Longitude)
		if meters <= anchorRadiusMeters && meters < bestMeters {
			bestID, bestMeters = station.ID, meters
		}
	}
	return bestID
}

// stationBase 는 카카오 장소명에서 역 기준명을 뽑는다. "서울역" → "서울", "강남역 2호선" → "강남",
// "서울역 공항철도" → "서울". 첫 낱말이 "역" 으로 끝나지 않으면(카페·편의점 등) "" 를 돌려준다.
func stationBase(name string) string {
	words := strings.Fields(strings.TrimSpace(name))
	if len(words) == 0 {
		return ""
	}
	word := words[0]
	if !strings.HasSuffix(word, "역") || len(word) <= len("역") {
		return ""
	}
	return strings.TrimSuffix(word, "역")
}
