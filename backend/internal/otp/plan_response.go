package otp

import (
	"strings"
	"time"
)

type response struct {
	graphQLErrors
	Data struct {
		PlanConnection struct {
			RoutingErrors []struct{ Code string } `json:"routingErrors"`
			Edges         []struct{ Node node }   `json:"edges"`
		} `json:"planConnection"`
	} `json:"data"`
}

type node struct {
	Start, End        string
	Duration          float64
	NumberOfTransfers int
	WalkDistance      float64
	Legs              []nodeLeg
}

// nodeLeg 는 OTP leg 원문.
type nodeLeg struct {
	Mode       string
	Duration   float64
	Distance   float64
	RentedBike bool
	TransitLeg bool
	// InterlineWithPreviousLeg: 앞 구간과 같은 열차를 내리지 않고 이어 탄 구간(GTFS block_id). itinerary() 가 합친다.
	InterlineWithPreviousLeg bool
	Start, End               struct{ ScheduledTime string }
	From                     struct {
		Name      string
		Latitude  float64 `json:"lat"`
		Longitude float64 `json:"lon"`
		Stop      *legStop
	}
	To struct {
		Name      string
		Latitude  float64 `json:"lat"`
		Longitude float64 `json:"lon"`
		Stop      *legStop
	}
	Route *struct {
		ShortName string
		GtfsID    string `json:"gtfsId"`
	}
	Trip *struct {
		GtfsID string `json:"gtfsId"`
	}
	Headsign           string
	IntermediatePlaces []struct {
		Name      string
		Latitude  float64 `json:"lat"`
		Longitude float64 `json:"lon"`
		Stop      *struct {
			GtfsID string `json:"gtfsId"`
		}
		Arrival *struct{ ScheduledTime string }
	}
	LegGeometry  *struct{ Points string }
	Steps        []legStep
	PreviousLegs []legTime
	NextLegs     []legTime
}

// legStep 은 OTP step 원문. Feature 는 union(Entrance·StairsUse 등)이라 Entrance 가 아니면 Name 이 빈다.
type legStep struct {
	RelativeDirection string
	AbsoluteDirection string
	StreetName        string
	BogusName         bool
	Distance          float64
	Latitude          float64 `json:"lat"`
	Longitude         float64 `json:"lon"`
	Exit              string
	Feature           *struct{ Name string }
}

// legStop 은 leg 양끝의 정류장(없으면 nil — 좌표 출발·도착). 생성 GTFS 의 지하철 승강장은 부모역(ST_…)을 가진다.
type legStop struct {
	GtfsID        string `json:"gtfsId"`
	ParentStation *struct {
		GtfsID string `json:"gtfsId"`
	} `json:"parentStation"`
}

// sameParentStation 은 두 정류장이 모두 있고 같은 부모역에 속하는지.
func sameParentStation(first, second *legStop) bool {
	return first != nil && second != nil && first.ParentStation != nil && second.ParentStation != nil &&
		first.ParentStation.GtfsID != "" && first.ParentStation.GtfsID == second.ParentStation.GtfsID
}

// leavesStation 은 도보 steps 에 역 출입구로 나가거나 들어오는 지점(EXIT_STATION·ENTER_STATION)이 있는지.
func leavesStation(steps []legStep) bool {
	for _, step := range steps {
		if step.RelativeDirection == "EXIT_STATION" || step.RelativeDirection == "ENTER_STATION" {
			return true
		}
	}
	return false
}

type legTime struct {
	Start    struct{ ScheduledTime string }
	Duration float64
}

// nearbyDepartures 는 기준 시각 ±3시간 안에서 소요시간이 비슷한 앞뒤 차만 돌려준다.
func nearbyDepartures(legs []legTime, reference string, referenceDurationSeconds float64) []string {
	base, err := time.Parse(time.RFC3339, reference)
	if err != nil {
		return nil
	}
	var out []string
	for _, leg := range legs {
		parsed, err := time.Parse(time.RFC3339, leg.Start.ScheduledTime)
		if err != nil {
			continue
		}
		if referenceDurationSeconds > 0 &&
			(leg.Duration < referenceDurationSeconds*0.5 || leg.Duration > referenceDurationSeconds*2) {
			continue
		}
		if duration := parsed.Sub(base); duration > -3*time.Hour && duration < 3*time.Hour && duration != 0 {
			out = append(out, leg.Start.ScheduledTime)
		}
	}
	return out
}

func (n node) itinerary() Itinerary {
	itinerary := Itinerary{Start: n.Start, End: n.End, DurationSeconds: n.Duration, Transfers: n.NumberOfTransfers,
		WalkDistanceMeters: n.WalkDistance}
	previousTo := "" // 앞 구간 하차 정류장 gtfsId(이어 탄 구간을 합칠 때 중간 정차로 넣는다)
	for _, nodeLeg := range n.Legs {
		leg := nodeLeg.leg()
		if last := len(itinerary.Legs) - 1; nodeLeg.InterlineWithPreviousLeg && last >= 0 &&
			itinerary.Legs[last].TransitLeg &&
			leg.TransitLeg {
			itinerary.Legs[last] = joinInterlined(itinerary.Legs[last], leg, previousTo)
		} else {
			itinerary.Legs = append(itinerary.Legs, leg)
		}
		previousTo = ""
		if nodeLeg.To.Stop != nil {
			previousTo = nodeLeg.To.Stop.GtfsID
		}
	}
	return itinerary
}

// leg 는 OTP leg 원문을 응답 Leg 로 바꾼다. 역 안 통로는 출입구에서 자른다(trimStationWalk).
func (l nodeLeg) leg() Leg {
	leg := Leg{Mode: l.Mode, Start: l.Start.ScheduledTime, End: l.End.ScheduledTime, DurationSeconds: l.Duration,
		DistanceMeters: l.Distance, FromName: l.From.Name, FromLatitude: l.From.Latitude, FromLongitude: l.From.Longitude,
		ToName: l.To.Name, ToLatitude: l.To.Latitude, ToLongitude: l.To.Longitude,
		RentedBike: l.RentedBike, TransitLeg: l.TransitLeg}
	if l.Route != nil {
		leg.Route = l.Route.ShortName
		leg.RouteID = l.Route.GtfsID
	}
	if l.TransitLeg && !strings.HasPrefix(leg.RouteID, "seoul:B_") { // 버스(배차 기반)는 HeadwaySeconds 로
		leg.PreviousDepartures = nearbyDepartures(l.PreviousLegs, leg.Start, leg.DurationSeconds)
		leg.NextDepartures = nearbyDepartures(l.NextLegs, leg.Start, leg.DurationSeconds)
	}
	if l.Trip != nil {
		leg.TripID, leg.LastTripID = l.Trip.GtfsID, l.Trip.GtfsID
	}
	if l.From.Stop != nil {
		leg.FromStopID = l.From.Stop.GtfsID
	}
	leg.InStation = l.Mode == "WALK" && sameParentStation(l.From.Stop, l.To.Stop) && !leavesStation(l.Steps)
	if len(l.IntermediatePlaces) > 0 {
		leg.NextStop = l.IntermediatePlaces[0].Name
	} else if l.TransitLeg {
		leg.NextStop = l.To.Name
	}
	if l.LegGeometry != nil {
		leg.Polyline = l.LegGeometry.Points
	}
	leg.Headsign = line2Headsign(leg.Route, leg.FromName, leg.NextStop, l.Headsign)
	leg.Steps = l.steps()
	trimStationWalk(&leg)
	leg.Stops = l.stops(leg.Start)
	return leg
}

func (l nodeLeg) steps() []Step {
	var steps []Step
	for _, nodeStep := range l.Steps {
		step := Step{Direction: nodeStep.RelativeDirection, AbsoluteDirection: nodeStep.AbsoluteDirection,
			DistanceMeters: nodeStep.Distance, Latitude: nodeStep.Latitude, Longitude: nodeStep.Longitude, Exit: nodeStep.Exit}
		if !nodeStep.BogusName { // OTP 가 이름 없는 길에 붙이는 생성 이름(path·sidewalk·pathway)은 안내에 쓰지 않는다
			step.Street = nodeStep.StreetName
		}
		if nodeStep.Feature != nil {
			step.Entrance = nodeStep.Feature.Name
		}
		steps = append(steps, step)
	}
	return steps
}

// stops 는 중간 정차 목록이다. start 는 leg 출발 시각(RFC3339)이고 정차마다 그 시각 기준 초를 붙인다.
func (l nodeLeg) stops(start string) []Stop {
	var stops []Stop
	legStart, startErr := time.Parse(time.RFC3339, start)
	for _, place := range l.IntermediatePlaces {
		stop := Stop{Name: place.Name, Latitude: place.Latitude, Longitude: place.Longitude}
		if place.Stop != nil {
			stop.StopID = place.Stop.GtfsID
		}
		if startErr == nil && place.Arrival != nil {
			if parsed, err := time.Parse(time.RFC3339, place.Arrival.ScheduledTime); err == nil {
				stop.OffsetSeconds = int(parsed.Sub(legStart).Seconds())
			}
		}
		stops = append(stops, stop)
	}
	return stops
}
