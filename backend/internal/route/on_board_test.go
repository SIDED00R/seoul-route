package route

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

func TestEntersStation(t *testing.T) {
	now := time.Date(2026, 11, 4, 14, 0, 0, 0, kst)
	// OTP 처럼 요청 시각(없으면 지금) 1분 뒤 서울역 승강장에서 타는 20분 지하철을 돌려준다. 역 ID 요청이 아니면 경로가 없다.
	stationOTP := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop != "seoul:ST_서울" {
			return nil, otp.ErrNoRoute
		}
		departure := now
		if request.Depart != nil {
			departure = *request.Depart
		}
		start := departure.Add(time.Minute).Format(time.RFC3339)
		end := departure.Add(21 * time.Minute).Format(time.RFC3339)
		return []otp.Itinerary{itineraryBetween(start, end,
			otp.Leg{Mode: "SUBWAY", Route: "5호선", TransitLeg: true, Start: start, End: end})}, nil
	}}
	// 서울역에서 북쪽 약 130m, 열차 안이다.
	onBoard := Point{Latitude: 37.5550, Longitude: 126.9721, Name: "현재 위치", OnBoard: true}
	cases := []struct {
		name  string
		modes []SegmentMode
	}{
		{"single_search_on_board_origin_no_entry_time", nil},
		{"segmented_search_on_board_origin_no_entry_time", []SegmentMode{ModeTransit}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) { checkEntersStation(t, stationOTP, now, onBoard, testCase.modes) })
	}
}

func checkEntersStation(t *testing.T, stationOTP *fakeOTP, now time.Time, onBoard Point, modes []SegmentMode) {
	planner := &Planner{OTP: stationOTP, Now: func() time.Time { return now }}
	planner.SetStations([]otp.Station{seoulStation})
	itineraries, err := planner.Plan(context.Background(),
		PlanRequest{Origin: onBoard, Destination: gangnam, Modes: modes})
	if err != nil {
		t.Fatal(err)
	}
	got := itineraries[0]
	if got.Start != "2026-11-04T14:01:00+09:00" || got.DurationSeconds != 1200 || got.DepartInSeconds != 60 {
		t.Errorf("Start, DurationSeconds, DepartInSeconds = %s, %v, %v, want 2026-11-04T14:01:00+09:00, 1200, 60",
			got.Start, got.DurationSeconds, got.DepartInSeconds)
	}
}

func TestNearestStation(t *testing.T) {
	t.Run("on_board_without_station_within_radius_no_route", func(t *testing.T) {
		// 서울역에서 약 470m. 좌표로 찾으면 열차 안에서 지상을 걷는 경로가 나온다.
		planner := &Planner{OTP: walkingOTP()}
		planner.SetStations([]otp.Station{seoulStation})
		origin := Point{Latitude: 37.5580, Longitude: 126.9721, Name: "현재 위치", OnBoard: true}
		_, err := planner.Plan(context.Background(), PlanRequest{Origin: origin, Destination: gangnam})
		if !errors.Is(err, otp.ErrNoRoute) {
			t.Errorf("err = %v, want ErrNoRoute", err)
		}
	})
}
