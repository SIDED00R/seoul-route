package route

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

var (
	seoul   = Point{Latitude: 37.5547, Longitude: 126.9707}
	yeouido = Point{Latitude: 37.5216, Longitude: 126.9243}
	gangnam = Point{Latitude: 37.4979, Longitude: 127.0276}
)

// fakeOTP 는 요청마다 answer 가 정한 itinerary 를 돌려준다. 탐색 변형·구간을 여러 goroutine 에서 부르므로 잠근다.
type fakeOTP struct {
	mutex  sync.Mutex
	answer func(otp.Request) ([]otp.Itinerary, error)
}

func (f *fakeOTP) Plan(_ context.Context, request otp.Request) ([]otp.Itinerary, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return f.answer(request)
}

// trainStop 은 planCandidates 가 출발지에 두는 역이다.
const trainStop = "seoul:ST_열차"

// planCandidates 는 이름표로 고르지 않은 후보를 점수순으로 돌려준다. 열차 안에서 떠나는 요청이면 Plan 이 고르지 않고 가장
// 빠른 것보다 너무 느린 것만 빼므로(choose) 출발지를 역에 선 열차 안으로 둔다. planner 의 가짜 OTP 에는 출발 역이 없는
// 요청으로 넘긴다.
func planCandidates(t *testing.T, planner *Planner, request PlanRequest) []otp.Itinerary {
	t.Helper()
	request.Origin.OnBoard = true
	planner.SetStations([]otp.Station{
		{ID: trainStop, Latitude: request.Origin.Latitude, Longitude: request.Origin.Longitude}})
	inner := planner.OTP
	planner.OTP = &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == trainStop {
			request.OriginStop = ""
		}
		return inner.Plan(context.Background(), request)
	}}
	itineraries, err := planner.Plan(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	return itineraries
}

// itineraryBetween 은 start~end 여정이다. Duration 은 두 시각의 차다.
func itineraryBetween(start, end string, legs ...otp.Leg) otp.Itinerary {
	startTime, _ := time.Parse(time.RFC3339, start)
	endTime, _ := time.Parse(time.RFC3339, end)
	return otp.Itinerary{Start: start, End: end, DurationSeconds: endTime.Sub(startTime).Seconds(), Legs: legs}
}

// walkingOTP 는 모든 요청에 14:00~14:30 도보 여정 하나를 돌려준다.
func walkingOTP() *fakeOTP {
	return &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			otp.Leg{Mode: "WALK"})}, nil
	}}
}
