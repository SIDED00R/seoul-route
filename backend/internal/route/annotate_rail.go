package route

import (
	"math"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
	"github.com/SIDED00R/seoul-route/backend/internal/subwaynotice"
)

// laterStopsMax 는 하차역 뒤의 역을 응답에 싣는 상한이다. 더 멀리 지나치면 앱이 위치로 역을 찾는다.
const laterStopsMax = 5

// annotateRail 은 지하철·철도 leg 에 타는 승강장 번호와 하차역 뒤에 서는 역을 붙인다.
func (p *Planner) annotateRail(itineraries []otp.Itinerary) {
	if p.RailPatterns == nil {
		return
	}
	for i := range itineraries {
		for j := range itineraries[i].Legs {
			leg := &itineraries[i].Legs[j]
			if !railMode(leg.Mode) {
				continue
			}
			leg.Platform = p.RailPatterns.Platform(localRouteID(leg.TripID), leg.FromName)
			leg.LaterStops = p.laterStops(*leg)
		}
	}
}

// SubwayNotices 는 노선을 타는 시간에 걸친 지하철 공지를 주는 쪽(subwaynotice.Poller)이다.
type SubwayNotices interface {
	Active(line string, from, to time.Time) []subwaynotice.Notice
}

// annotateSubwayNotices 는 지하철·철도 leg 에 그 노선의 공지를 붙인다.
func (p *Planner) annotateSubwayNotices(itineraries []otp.Itinerary) {
	if p.Notices == nil {
		return
	}
	for i := range itineraries {
		for j := range itineraries[i].Legs {
			leg := &itineraries[i].Legs[j]
			start, startErr := time.Parse(time.RFC3339, leg.Start)
			end, endErr := time.Parse(time.RFC3339, leg.End)
			if railMode(leg.Mode) && startErr == nil && endErr == nil {
				leg.Notices = p.Notices.Active(leg.Route, start, end)
			}
		}
	}
}

// laterStops 는 leg 를 내리는 열차가 하차역 뒤에 서는 역이다. 좌표를 모르는 역이 나오면 거기서 끊는다.
func (p *Planner) laterStops(leg otp.Leg) []otp.Stop {
	var stops []otp.Stop
	previous := Point{Latitude: leg.ToLatitude, Longitude: leg.ToLongitude}
	for _, name := range p.RailPatterns.StationsAfter(localRouteID(leg.LastTripID), leg.ToName) {
		if len(stops) == laterStopsMax {
			break
		}
		station, ok := p.findNearestNamed(name, previous)
		if !ok {
			break
		}
		stops = append(stops, otp.Stop{Name: name, Latitude: station.Latitude, Longitude: station.Longitude})
		previous = Point{Latitude: station.Latitude, Longitude: station.Longitude}
	}
	return stops
}

// findNearestNamed 는 이름이 name 인 부모역 중 near 에서 가장 가까운 것이다. 양평(5호선, 경의중앙선)처럼 이름이 같은 역이
// 여러 곳에 있다.
func (p *Planner) findNearestNamed(name string, near Point) (otp.Station, bool) {
	p.mutex.RLock()
	stations := p.stations
	p.mutex.RUnlock()
	var best otp.Station
	bestMeters := math.Inf(1)
	for _, station := range stations {
		if railpattern.NormalizeStation(station.Name) != name {
			continue
		}
		meters := geo.DistanceMeters(near.Latitude, near.Longitude, station.Latitude, station.Longitude)
		if meters < bestMeters {
			best, bestMeters = station, meters
		}
	}
	return best, !math.IsInf(bestMeters, 1)
}
