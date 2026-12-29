package route

import (
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
)

// 역 ID 앵커링에서 빠지는 출입구↔승강장 시간을 보정한다.
// 변경 시 gtfs/internal/build/pathways.go와 값을 맞추고 그래프를 재생성한다.
const (
	stationEntrySeconds = 120.0
	stationExitSeconds  = 60.0
)

// viaTransferSeconds 는 역 ID 로 앵커링된 경유지(체류 0)에서 구간별 탐색이 다음 구간 출발에 두는 환승 여유(초).
// realtime.TransferSlackSeconds(OTP transferSlack)과 같은 값.
const viaTransferSeconds = realtime.TransferSlackSeconds

// boardsStationFirst 는 첫 leg 가 그 역 승강장에서 바로 타는 지하철·철도인지. 앵커링된 출발지에서 OTP 는 이런 후보만
// 승강장에서 시작하고, 나머지(도보·자전거·버스)는 출입구에서 걷기 시작한다.
func boardsStationFirst(itinerary otp.Itinerary) bool {
	return len(itinerary.Legs) > 0 && itinerary.Legs[0].TransitLeg && railMode(itinerary.Legs[0].Mode)
}

// alightsStationLast 는 마지막 leg 가 그 역 승강장에서 내리는 지하철·철도인지.
func alightsStationLast(itinerary otp.Itinerary) bool {
	return len(itinerary.Legs) > 0 && itinerary.Legs[len(itinerary.Legs)-1].TransitLeg &&
		railMode(itinerary.Legs[len(itinerary.Legs)-1].Mode)
}

func railMode(mode string) bool { return mode == "SUBWAY" || mode == "RAIL" }

// applyStationSlack 은 앵커링된 출발지 승강장에서 바로 타는 후보의 출발(Start)을 진입시간만큼 앞당기고, 앵커링된 도착지
// 승강장에서 내리는 후보의 도착(End)을 이탈시간만큼 늦춘다. leg 시각은 그대로라 첫 leg 앞·끝 leg 뒤에 틈이 생기고, 실시간
// 보정은 첫 leg 앞 틈을 접근시간으로 센다. base 는 출발 시각 요청의 기준 시각이고, 도착 시각 요청이면 nil 이다.
func applyStationSlack(itineraries []otp.Itinerary, originAnchored, destinationAnchored bool, base *time.Time) {
	for i := range itineraries {
		itinerary := &itineraries[i]
		if originAnchored {
			switch {
			case boardsStationFirst(*itinerary):
				if start, err := time.Parse(time.RFC3339, itinerary.Start); err == nil {
					itinerary.Start = start.Add(-time.Duration(stationEntrySeconds) * time.Second).Format(time.RFC3339)
					itinerary.DurationSeconds += stationEntrySeconds
				}
			case base == nil:
				// 도착 시각 요청은 originDepart 가 밀지 않았으므로 되돌릴 것이 없다.
			case !hasTransit(*itinerary):
				// 승강장에 가지 않으므로 originDepart 로 밀린 만큼(최대 진입시간) 앞당겨 요청 시각에 출발하게 한다.
				if start, err := time.Parse(time.RFC3339, itinerary.Legs[0].Start); err == nil {
					back := start.Sub(*base)
					if back > time.Duration(stationEntrySeconds)*time.Second {
						back = time.Duration(stationEntrySeconds) * time.Second
					}
					if back > 0 {
						shiftItinerary(itinerary, -back)
					}
				}
			}
		}
		if destinationAnchored && alightsStationLast(*itinerary) {
			if end, err := time.Parse(time.RFC3339, itinerary.End); err == nil {
				itinerary.End = end.Add(time.Duration(stationExitSeconds) * time.Second).Format(time.RFC3339)
				itinerary.DurationSeconds += stationExitSeconds
			}
		}
	}
}

// shiftItinerary 는 여정과 모든 leg 의 시각을 delta 만큼 옮긴다.
func shiftItinerary(itinerary *otp.Itinerary, delta time.Duration) {
	itinerary.Start = shiftRFC3339(itinerary.Start, delta.Seconds())
	itinerary.End = shiftRFC3339(itinerary.End, delta.Seconds())
	for k := range itinerary.Legs {
		itinerary.Legs[k].Start = shiftRFC3339(itinerary.Legs[k].Start, delta.Seconds())
		itinerary.Legs[k].End = shiftRFC3339(itinerary.Legs[k].End, delta.Seconds())
	}
}

// originDepart 는 출발지에서 mode 로 떠나는 탐색의 OTP 요청 시각이다. 앵커링된 출발지에서는 출입구에서 승강장까지 가는 동안
// 떠나는 차를 못 타므로 요청 시각(없으면 지금)을 진입시간만큼 뒤로 민다. 승강장에 가지 않는 버스 탐색은 밀지 않는다.
func (p *Planner) originDepart(request PlanRequest, mode SegmentMode) *time.Time {
	entersPlatform := anchorsSegment(mode) && mode != ModeBus && entersStation(request.Origin) &&
		p.anchor(request.Origin) != ""
	if !entersPlatform || request.Arrive != nil {
		return request.Depart
	}
	base := p.now()
	if request.Depart != nil {
		base = *request.Depart
	}
	base = base.Add(time.Duration(stationEntrySeconds) * time.Second)
	return &base
}
