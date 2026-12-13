package route

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// busEachSegment 는 경유 탐색에 14:00~14:30 버스 "via" 를, 구간 요청마다 요청 시각(없으면 14:00)부터 20분 걸리는
// 버스 "b" 를 돌려준다.
func busEachSegment() *fakeOTP {
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if len(request.Via) > 0 {
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
				otp.Leg{Mode: "BUS", Route: "via", FromName: "A", ToName: "B"})}, nil
		}
		departure := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
		if request.Depart != nil {
			departure = *request.Depart
		}
		return []otp.Itinerary{itineraryBetween(departure.Format(time.RFC3339),
			departure.Add(20*time.Minute).Format(time.RFC3339),
			otp.Leg{Mode: "BUS", Route: "b", FromName: "x", ToName: "y", TransitLeg: true})}, nil
	}}
}

func TestHasStay(t *testing.T) {
	t.Run("stay_via_skips_otp_via_search", func(t *testing.T) {
		stay := Point{Latitude: yeouido.Latitude, Longitude: yeouido.Longitude, StayMinutes: 30}
		itineraries, err := (&Planner{OTP: busEachSegment()}).Plan(context.Background(),
			PlanRequest{Origin: seoul, Destination: gangnam, Via: []Point{stay}})
		if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Route != "b" {
			t.Errorf("itineraries = %+v, err = %v, want only the segmented bus b itinerary", itineraries, err)
		}
	})
}
