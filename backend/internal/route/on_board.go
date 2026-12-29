package route

import (
	"math"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// onBoardRadiusMeters 는 열차 안 위치에서 역을 찾는 반경(초기값)이다. 지하 위치는 대부분 역에서 와이파이로 잡히므로(실측)
// 역사 크기와 위치 오차를 덮되, 역 간격(대개 1km 안팎)의 절반을 넘지 않게 둔다.
const onBoardRadiusMeters = 300

// NearestStation 은 좌표에서 onBoardRadiusMeters 안의 가장 가까운 부모역이다. 없으면 ok 가 false 다.
func (p *Planner) NearestStation(latitude, longitude float64) (nearest otp.Station, ok bool) {
	p.mutex.RLock()
	stations := p.stations
	p.mutex.RUnlock()
	nearestMeters := math.Inf(1)
	for _, station := range stations {
		meters := geo.DistanceMeters(latitude, longitude, station.Latitude, station.Longitude)
		if meters <= onBoardRadiusMeters && meters < nearestMeters {
			nearest, nearestMeters, ok = station, meters, true
		}
	}
	return nearest, ok
}

// entersStation 은 앵커링된 출발지에서 출입구→승강장 진입시간을 붙여야 하는지. 열차 안 출발지는 이미 승강장에 있다.
func entersStation(origin Point) bool { return !origin.OnBoard }
