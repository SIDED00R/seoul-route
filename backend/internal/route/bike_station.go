package route

import (
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/gbfs"
	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// BikeStations 는 따릉이 대여소 실시간 스냅샷을 주는 쪽(gbfs.Poller). stale 이면 붙이지 않는다.
type BikeStations interface {
	Current() (*gbfs.Snapshot, bool)
}

// BikeStationMatchMeters: leg 출발점에서 이만큼 안에 있는 대여소만 같은 곳으로 본다. OTP 는 우리가 만든 GBFS 피드의
// 좌표를 그대로 쓰므로 정상적으로는 0m 다. 이 값은 좌표 반올림·피드 갱신으로 어긋나는 경우만 흡수한다.
const BikeStationMatchMeters = 30.0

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

// findStation 은 이름이 같은 대여소를, 없으면 BikeStationMatchMeters 안의 가장 가까운 대여소를 돌려준다.
func findStation(stations []gbfs.Station, name string, latitude, longitude float64) *gbfs.Station {
	want := strings.TrimSpace(name)
	best := -1
	bestMeters := BikeStationMatchMeters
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
