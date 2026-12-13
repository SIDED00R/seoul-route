package route

import "github.com/SIDED00R/seoul-route/backend/internal/otp"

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
			previous := leg.FromName
			if count := len(leg.Stops); count > 0 {
				previous = leg.Stops[count-1].Name
			}
			leg.FastExit = p.FastExits.Lookup(leg.Route, leg.ToName, previous)
		}
	}
}
