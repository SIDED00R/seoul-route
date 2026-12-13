package route

import (
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// annotateTransitMetadata 는 대중교통 구간에 GTFS 배차와 노선 색을 붙인다.
func (p *Planner) annotateTransitMetadata(itineraries []otp.Itinerary) {
	if len(p.Headways) == 0 && len(p.RouteStyles) == 0 {
		return
	}
	for i := range itineraries {
		for j := range itineraries[i].Legs {
			leg := &itineraries[i].Legs[j]
			if !leg.TransitLeg {
				continue
			}
			id := localRouteID(leg.RouteID)
			if headway, ok := p.Headways[id]; ok {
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
