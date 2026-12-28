package route

import (
	"fmt"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// maxBuildingSeconds 는 건물 안에서 걸리는 시간의 입력 상한(초)이다.
const maxBuildingSeconds = 1800

func validateBuildingSeconds(request PlanRequest) error {
	for _, point := range []Point{request.Origin, request.Destination} {
		if point.BuildingSeconds < 0 || point.BuildingSeconds > maxBuildingSeconds {
			return fmt.Errorf("%w: building_seconds 는 0~%d", ErrBadRequest, maxBuildingSeconds)
		}
	}
	return nil
}

// buildingTimes 는 출발지에서 건물 밖으로 나오는 시간과 도착지에서 건물에 들어가 올라가는 시간이다.
func buildingTimes(request PlanRequest) (origin, destination time.Duration) {
	if !request.Origin.OnBoard {
		origin = time.Duration(request.Origin.BuildingSeconds) * time.Second
	}
	return origin, time.Duration(request.Destination.BuildingSeconds) * time.Second
}

// toOutdoorTimes 는 요청 시각을 건물 밖의 시각(밖에 나오는 때, 건물 앞에 닿아야 하는 때)으로 옮긴 요청과, 옮기기 전 요청이
// 지금 출발인지를 돌려준다. 지금 출발도 Depart 가 채워지지만 OTP 는 지금부터 15시간 안이면 따릉이 잔여대수를 반영한다.
func toOutdoorTimes(request PlanRequest, now time.Time) (PlanRequest, bool) {
	origin, destination := buildingTimes(request)
	departsNow := request.Depart == nil && request.Arrive == nil
	switch {
	case request.Arrive != nil:
		arrive := request.Arrive.Add(-destination)
		request.Arrive = &arrive
	case request.Depart != nil:
		depart := request.Depart.Add(origin)
		request.Depart = &depart
	case origin > 0:
		depart := now.Add(origin)
		request.Depart = &depart
	}
	return request, departsNow
}

// addBuildingTimes 는 건물 밖 시각으로 찾은 여정의 출발과 도착을 건물 안까지 넓힌다. leg 시각은 그대로라 첫 leg 앞에 틈이
// 생기고, 실시간 보정은 그 틈을 접근시간으로 센다.
func addBuildingTimes(itineraries []otp.Itinerary, origin, destination time.Duration) {
	for i := range itineraries {
		itinerary := &itineraries[i]
		itinerary.Start = shiftRFC3339(itinerary.Start, -origin.Seconds())
		itinerary.End = shiftRFC3339(itinerary.End, destination.Seconds())
		itinerary.DurationSeconds += (origin + destination).Seconds()
	}
}
