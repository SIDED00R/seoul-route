package route

import (
	"context"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

var seoulStation = otp.Station{ID: "seoul:ST_서울", Name: "서울", Lat: 37.5538, Lon: 126.9721}

// 출발지가 역으로 앵커링되면 승강장에서 바로 타는 지하철 후보의 출발이 진입 2분만큼 앞당겨진다(14:05 → 14:03).
func TestStationBase(t *testing.T) {
	cases := []struct {
		name      string
		placeName string
		wantStart string
	}{
		{"station_word_then_line_name_anchored", "서울역 공항철도", "2026-09-14T14:03:00+09:00"},
		// 앱의 현재 위치 이름은 늘 "현재 위치" 로 시작한다. 건물 이름이 역이어도 좌표 출발을 유지한다.
		{"current_location_ending_in_station_not_anchored", "현재 위치 · 서울역", "2026-09-14T14:05:00+09:00"},
		{"empty_name_not_anchored", "", "2026-09-14T14:05:00+09:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			planner := &Planner{OTP: platformSubwayOTP()}
			planner.SetStations([]otp.Station{seoulStation})
			origin := Point{Lat: 37.55407, Lon: 126.97070, Name: tc.placeName}
			itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: origin, Destination: gangnam})
			if err != nil {
				t.Fatal(err)
			}
			if itineraries[0].Start != tc.wantStart {
				t.Errorf("Start = %s, want %s", itineraries[0].Start, tc.wantStart)
			}
		})
	}
}

func TestAnchor(t *testing.T) {
	t.Run("same_name_station_beyond_radius_not_anchored", func(t *testing.T) {
		planner := &Planner{OTP: platformSubwayOTP()}
		planner.SetStations([]otp.Station{seoulStation, {ID: "seoul:ST_강남", Name: "강남", Lat: 37.4979, Lon: 127.0276}})
		// 서울역 앞 좌표에 이름만 "강남역" 이다. 강남 부모역은 1km 밖이다.
		origin := Point{Lat: 37.55407, Lon: 126.97070, Name: "강남역 2호선"}
		itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: origin, Destination: yeouido})
		if err != nil {
			t.Fatal(err)
		}
		if itineraries[0].Start != "2026-09-14T14:05:00+09:00" {
			t.Errorf("Start = %s, want 2026-09-14T14:05:00+09:00", itineraries[0].Start)
		}
	})
}
