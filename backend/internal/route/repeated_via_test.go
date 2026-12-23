package route

import (
	"context"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// sameEndsNoRouteOTP 는 OTP 처럼 두 끝의 좌표나 역이 같은 구간에 경로 없음을 준다. 경유 탐색도 경로 없음이고, 나머지
// 구간은 14:00~14:30 도보다.
func sameEndsNoRouteOTP() *fakeOTP {
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		sameStop := request.OriginStop != "" && request.OriginStop == request.DestinationStop
		if len(request.Via) > 0 || sameStop || request.Origin == request.Destination {
			return nil, otp.ErrNoRoute
		}
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			otp.Leg{Mode: "WALK"})}, nil
	}}
}

func TestDropRepeatedVias(t *testing.T) {
	station := Point{Latitude: 37.5547, Longitude: 126.9707, Name: "서울역"}
	sameStation := Point{Latitude: 37.5530, Longitude: 126.9726, Name: "서울역 4호선"}
	tests := []struct {
		name     string
		origin   Point
		via      []Point
		wantLegs int // 가짜 OTP 가 구간마다 도보 하나를 주므로 탐색한 구간 수와 같다
	}{
		{"same_coordinates_as_origin", yeouido, []Point{yeouido}, 1},
		{"same_station_as_origin", station, []Point{sameStation}, 1},
		{"same_via_twice", yeouido, []Point{seoul, seoul}, 2},
		{"same_as_destination", yeouido, []Point{seoul, gangnam}, 2},
		{"return_to_origin_kept", yeouido, []Point{seoul, yeouido}, 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			planner := &Planner{OTP: sameEndsNoRouteOTP()}
			planner.SetStations([]otp.Station{seoulStation})
			itineraries, err := planner.Plan(context.Background(),
				PlanRequest{Origin: test.origin, Destination: gangnam, Via: test.via})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(itineraries[0].Legs); got != test.wantLegs {
				t.Errorf("legs = %d, want %d", got, test.wantLegs)
			}
		})
	}
}
