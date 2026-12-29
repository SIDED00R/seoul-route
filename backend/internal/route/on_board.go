package route

import (
	"math"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// onBoardRadiusMeters 는 열차 안 위치에서 역을 찾는 반경(초기값)이다. 지하 위치는 대부분 역에서 와이파이로 잡히므로(실측)
// 역사 크기와 위치 오차를 덮되, 역 간격(대개 1km 안팎)의 절반을 넘지 않게 둔다.
const onBoardRadiusMeters = 300

// NearestStation 은 좌표에서 onBoardRadiusMeters 안의 가장 가까운 부모역과, 그 역에서 가장 가까운 자리(승강장이나 역 좌표)다.
// 역 좌표도 보는 것은 앱이 역 좌표로도 묻기 때문이다(later_stops). 없으면 ok 가 false 다.
func (p *Planner) NearestStation(latitude, longitude float64) (nearest otp.Station, position geo.Point, ok bool) {
	p.mutex.RLock()
	stations := p.stations
	p.mutex.RUnlock()
	nearestMeters := math.Inf(1)
	observe := func(station otp.Station, point geo.Point) {
		meters := geo.DistanceMeters(latitude, longitude, point.Latitude, point.Longitude)
		if meters <= onBoardRadiusMeters && meters < nearestMeters {
			nearest, position, nearestMeters, ok = station, point, meters, true
		}
	}
	for _, station := range stations {
		observe(station, geo.Point{Latitude: station.Latitude, Longitude: station.Longitude})
		for _, platform := range station.Platforms {
			observe(station, platform)
		}
	}
	return nearest, position, ok
}

// entersStation 은 앵커링된 출발지에서 출입구→승강장 진입시간을 붙여야 하는지. 열차 안 출발지는 이미 승강장에 있다.
func entersStation(origin Point) bool { return !origin.OnBoard }
