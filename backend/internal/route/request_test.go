package route

import (
	"context"
	"errors"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

func TestSatisfies(t *testing.T) {
	t.Run("bike_locked_without_rental_dropped", func(t *testing.T) {
		fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
			return []otp.Itinerary{
				itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:02:00+09:00",
					otp.Leg{Mode: "WALK", ToName: "강남"}),
				itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:09:00+09:00",
					otp.Leg{Mode: "WALK"}, otp.Leg{Mode: "BICYCLE", RentedBike: true, ToName: "강남"}),
			}, nil
		}}
		itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(),
			PlanRequest{Origin: seoul, Destination: gangnam, Modes: []SegmentMode{ModeBike}})
		if err != nil || len(itineraries) != 1 || !itineraries[0].Legs[1].RentedBike {
			t.Errorf("itineraries = %+v, err = %v, want only the rental itinerary", itineraries, err)
		}
	})

	t.Run("transit_locked_without_transit_leg_no_route", func(t *testing.T) {
		fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:02:00+09:00",
				otp.Leg{Mode: "WALK"})}, nil
		}}
		_, err := (&Planner{OTP: fake}).Plan(context.Background(),
			PlanRequest{Origin: seoul, Destination: gangnam, Modes: []SegmentMode{ModeTransit}})
		if !errors.Is(err, otp.ErrNoRoute) {
			t.Errorf("err = %v, want ErrNoRoute", err)
		}
	})
}
