package otp

import "time"

const query = `
query Plan($origin: PlanLabeledLocationInput!, $destination: PlanLabeledLocationInput!,
           $via: [PlanViaLocationInput!], $modes: PlanModesInput, $preferences: PlanPreferencesInput,
           $dateTime: PlanDateTimeInput, $first: Int) {
  planConnection(origin: $origin, destination: $destination, via: $via, modes: $modes,
                 preferences: $preferences, dateTime: $dateTime, first: $first) {
    routingErrors { code }
    edges { node {
      start end duration numberOfTransfers walkDistance
      legs { mode duration distance rentedBike transitLeg interlineWithPreviousLeg
             start { scheduledTime } end { scheduledTime }
             from { name lat lon stop { gtfsId parentStation { gtfsId } } }
             to { name lat lon stop { gtfsId parentStation { gtfsId } } } route { shortName gtfsId }
             trip { gtfsId }
             headsign intermediatePlaces { name lat lon stop { gtfsId } arrival { scheduledTime } }
             legGeometry { points }
             steps { relativeDirection absoluteDirection streetName bogusName distance lat lon exit
                     feature { ... on Entrance { name } } }
             previousLegs(numberOfLegs: 5) { start { scheduledTime } duration }
             nextLegs(numberOfLegs: 7) { start { scheduledTime } duration } }
    } }
  }
}`

// bikeWalkReluctance 2.0: 자전거를 끌고 걷는 시간에 곱하는 비용. OTP 기본 5.0 에서는 끌어야 지나가는 구간
// (bicycle=dismount 인 한강 다리 보도 등)을 피해 크게 돌아간다. docs/bicycle-routing.md
const bikeWalkReluctance = 2.0

// repeatedViaOffset 은 다시 지나는 경유지를 옮기는 간격(위도, 약 0.1m)이다. 좌표가 똑같은 경유지가 둘이면 OTP 가
// "Duplicate key" 로 요청 전체를 거절한다(실측).
const repeatedViaOffset = 1e-6

type Coordinate struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Modes 는 planConnection의 이동 수단 조건이다. BICYCLE_RENTAL은 WALK와 함께 사용한다.
type Modes struct {
	Direct      []string `json:"direct,omitempty"`
	Transit     *Transit `json:"transit,omitempty"`
	Only        bool     `json:"directOnly,omitempty"`
	TransitOnly bool     `json:"transitOnly,omitempty"` // 대중교통 없는 direct 후보를 억제한다
}

type Transit struct {
	Access   []string      `json:"access"`
	Egress   []string      `json:"egress"`
	Transfer []string      `json:"transfer"`
	Modes    []TransitMode `json:"transit,omitempty"` // 비면 전 수단. 지하철만·버스만 탐색에 쓴다
}

type TransitMode struct {
	Mode string `json:"mode"` // SUBWAY, BUS, RAIL ...
}

type Request struct {
	Origin, Destination Coordinate
	// OriginStop/DestinationStop 이 있으면 좌표 대신 역(gtfsId, 예 "seoul:ST_서울")으로 요청한다. OTP 가 역 안에서
	// 여정에 맞는 stop 을 고른다.
	OriginStop, DestinationStop string
	Via                         []Coordinate
	ViaStops                    []string // Via 와 같은 길이. 비어 있지 않은 항목은 좌표 대신 그 역 ID 로 경유한다
	Modes                       Modes
	WalkSpeedMetersPerSecond    float64 // 0 이면 OTP 기본
	WalkReluctance              float64 // 걷는 시간에 곱하는 비용. 클수록 덜 걷는 여정을 찾는다. 0 이면 OTP 기본
	BikeSpeedMetersPerSecond    float64
	Depart                      *time.Time // nil = 지금 출발
	Arrive                      *time.Time // 이 시각까지 도착(latestArrival). 있으면 Depart 는 쓰지 않는다
	First                       int
}

func queryVariables(request Request) map[string]any {
	variables := map[string]any{
		"origin":      location(request.Origin, request.OriginStop),
		"destination": location(request.Destination, request.DestinationStop),
		"modes":       request.Modes, // 생략하면 via 처리에서 OTP NPE(실측) — 항상 보낸다
		"first":       request.First,
	}
	if len(request.Via) > 0 {
		variables["via"] = viaVisits(request)
	}
	preferences := map[string]any{"bicycle": bicyclePreferences(request.BikeSpeedMetersPerSecond)}
	walk := map[string]any{}
	if request.WalkSpeedMetersPerSecond > 0 {
		walk["speed"] = request.WalkSpeedMetersPerSecond
	}
	if request.WalkReluctance > 0 {
		walk["reluctance"] = request.WalkReluctance
	}
	if len(walk) > 0 {
		preferences["walk"] = walk
	}
	variables["preferences"] = map[string]any{"street": preferences}
	switch {
	case request.Arrive != nil:
		variables["dateTime"] = map[string]any{"latestArrival": request.Arrive.Format(time.RFC3339)}
	case request.Depart != nil:
		variables["dateTime"] = map[string]any{"earliestDeparture": request.Depart.Format(time.RFC3339)}
	}
	return variables
}

// viaVisits 는 경유지 목록이다. 앞에 나온 좌표가 다시 나오면 repeatedViaOffset 만큼 옮긴다.
func viaVisits(request Request) []map[string]any {
	visits := make([]map[string]any, 0, len(request.Via))
	repeats := map[Coordinate]int{}
	for i, coordinate := range request.Via {
		visit := map[string]any{"minimumWaitTime": "PT0S"}
		if i < len(request.ViaStops) && request.ViaStops[i] != "" {
			visit["stopLocationIds"] = []string{request.ViaStops[i]}
		} else {
			moved := coordinate
			moved.Latitude += float64(repeats[coordinate]) * repeatedViaOffset
			visit["coordinate"] = moved
			repeats[coordinate]++
		}
		visits = append(visits, map[string]any{"visit": visit})
	}
	return visits
}

// bicyclePreferences 는 자전거 선호. 최적화 기준은 소요시간(SHORTEST_DURATION)이다 — OTP 기본 SAFE_STREETS 는
// 자전거길을 우대해 더 오래 걸리는 경로를 고른다. speed 는 평지 최대속도이며 0 이면 OTP 기본값을 쓴다.
func bicyclePreferences(speed float64) map[string]any {
	preferences := map[string]any{
		"optimization": map[string]any{"type": "SHORTEST_DURATION"},
		"walk":         map[string]any{"cost": map[string]any{"reluctance": bikeWalkReluctance}},
	}
	if speed > 0 {
		preferences["speed"] = speed
	}
	return preferences
}

func location(coordinate Coordinate, stop string) map[string]any {
	if stop != "" {
		return map[string]any{"location": map[string]any{"stopLocation": map[string]any{"stopLocationId": stop}}}
	}
	return map[string]any{"location": map[string]any{"coordinate": coordinate}}
}
