package route

import (
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/fastexit"
	"github.com/SIDED00R/seoul-route/backend/internal/gbfs"
	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
)

// bikeStationMatchMeters: leg 출발점에서 이만큼 안에 있는 대여소만 같은 곳으로 본다. OTP 는 우리가 만든 GBFS 피드의
// 좌표를 그대로 쓰므로 정상적으로는 0m 다. 이 값은 좌표 반올림·피드 갱신으로 어긋나는 경우만 흡수한다.
const bikeStationMatchMeters = 30.0

// annotateTransitMetadata 는 대중교통 구간에 GTFS 배차와 노선 색을 붙인다.
func (p *Planner) annotateTransitMetadata(itineraries []otp.Itinerary) {
	if len(p.HeadwaySeconds) == 0 && len(p.RouteStyles) == 0 {
		return
	}
	for i := range itineraries {
		for j := range itineraries[i].Legs {
			leg := &itineraries[i].Legs[j]
			if !leg.TransitLeg {
				continue
			}
			id := localRouteID(leg.RouteID)
			if headway, ok := p.HeadwaySeconds[id]; ok {
				leg.HeadwaySeconds = headway
			}
			if style, ok := p.RouteStyles[id]; ok {
				leg.Color = style.Color
				leg.TextColor = style.TextColor
			}
		}
	}
}

func localRouteID(id string) string {
	if _, local, ok := strings.Cut(id, ":"); ok {
		return local
	}
	return id
}

// annotateFastExits 는 지하철 leg 에 하차역의 설비 앞 칸-문을 붙인다. 승강장 방향은 하차 직전 정차역(중간 정차가
// 없으면 탑승역)으로 정한다.
func (p *Planner) annotateFastExits(itineraries []otp.Itinerary) {
	if p.FastExits == nil {
		return
	}
	for i := range itineraries {
		for j := range itineraries[i].Legs {
			leg := &itineraries[i].Legs[j]
			if leg.Mode != "SUBWAY" {
				continue
			}
			leg.FastExit = p.FastExits.Lookup(leg.Route, leg.ToName, findPreviousStop(*leg))
		}
	}
}

// findPreviousStop 은 하차 직전 정차역이다. 중간 정차가 없으면 탑승역.
func findPreviousStop(leg otp.Leg) string {
	if count := len(leg.Stops); count > 0 {
		return leg.Stops[count-1].Name
	}
	return leg.FromName
}

// annotateFastTransfers 는 같은 역에서 다른 열차로 갈아타는 지하철·철도 leg 에 갈아탈 승강장으로 가는 통로의 칸-문을 붙인다.
// 하차역 설비를 붙인 뒤에 부른다.
func (p *Planner) annotateFastTransfers(itineraries []otp.Itinerary) {
	if p.FastTransfers == nil {
		return
	}
	for i := range itineraries {
		legs := itineraries[i].Legs
		for j := range legs {
			leg := &legs[j]
			next := findNextRide(legs, j)
			if !railMode(leg.Mode) || next == nil || !railMode(next.Mode) ||
				railpattern.NormalizeStation(leg.ToName) != railpattern.NormalizeStation(next.FromName) {
				continue
			}
			nextStop := next.ToName
			if len(next.Stops) > 0 {
				nextStop = next.Stops[0].Name
			}
			leg.FastExit = p.FastTransfers.Apply(leg.FastExit, fastexit.Transfer{
				Line: leg.Route, Station: leg.ToName, Previous: findPreviousStop(*leg),
				ToLine: next.Route, Next: nextStop,
			})
		}
	}
}

// findNextRide 는 legs[at] 에서 내려 걷기만 하고 타는 다음 대중교통 leg 다. 없으면 nil.
func findNextRide(legs []otp.Leg, at int) *otp.Leg {
	for i := at + 1; i < len(legs); i++ {
		if legs[i].TransitLeg {
			return &legs[i]
		}
		if legs[i].Mode != "WALK" {
			return nil
		}
	}
	return nil
}

// BikeStations 는 따릉이 대여소 실시간 스냅샷을 주는 쪽(gbfs.Poller). Current 의 둘째 값은 스냅샷이 오래됐는지다.
type BikeStations interface {
	Current() (*gbfs.Snapshot, bool)
}

// annotateBikeStations 는 따릉이 대여 구간에 빌릴 대여소의 남은 자전거 대수를 붙인다. 대여소를 못 찾거나
// 스냅샷이 오래됐으면 붙이지 않는다(앱은 그때 대수를 보여 주지 않는다).
func (p *Planner) annotateBikeStations(itineraries []otp.Itinerary) {
	if p.Bikes == nil {
		return
	}
	snapshot, stale := p.Bikes.Current()
	if snapshot == nil || stale {
		return
	}
	for i := range itineraries {
		for j := range itineraries[i].Legs {
			leg := &itineraries[i].Legs[j]
			if !leg.RentedBike {
				continue
			}
			if station := findStation(snapshot.Stations, leg.FromName, leg.FromLatitude, leg.FromLongitude); station != nil {
				leg.BikesAvailable = station.Bikes
				leg.HasBikeCount = true
			}
		}
	}
}

// findStation 은 이름이 같은 대여소를, 없으면 bikeStationMatchMeters 안의 가장 가까운 대여소를 돌려준다.
func findStation(stations []gbfs.Station, name string, latitude, longitude float64) *gbfs.Station {
	want := strings.TrimSpace(name)
	best := -1
	bestMeters := bikeStationMatchMeters
	for i := range stations {
		station := &stations[i]
		if strings.TrimSpace(station.Name) == want {
			return station
		}
		if meters := geo.DistanceMeters(latitude, longitude, station.Latitude, station.Longitude); meters <= bestMeters {
			best, bestMeters = i, meters
		}
	}
	if best < 0 {
		return nil
	}
	return &stations[best]
}
