package route

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// itineraryLasting 은 시각 없이 소요·환승만 정한 여정이다. 시각이 없어 Plan 은 출발 대기를 0 으로 둔다.
func itineraryLasting(durationSeconds float64, transfers int, legs ...otp.Leg) otp.Itinerary {
	return otp.Itinerary{DurationSeconds: durationSeconds, Transfers: transfers, Legs: legs}
}

func TestRank(t *testing.T) {
	t.Run("two_minutes_faster_with_one_more_transfer_ranked_behind", checkRankTwoMinutesFasterRankedBehind)

	t.Run("five_minutes_faster_with_one_more_transfer_ranked_ahead", checkRankFiveMinutesFasterRankedAhead)

	t.Run("rental_four_minutes_faster_ranked_behind", checkRankRentalFourMinutesFasterRankedBehind)

	t.Run("departure_wait_counted_in_total", checkRankDepartureWaitCountedInTotal)

	t.Run("over_thirty_minutes_slower_than_best_dropped", checkRankOverThirtyMinutesSlowerDropped)
}

func checkRankTwoMinutesFasterRankedBehind(t *testing.T) {
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{
			itineraryLasting(2280, 2, otp.Leg{Mode: "BUS", Route: "a"}),
			itineraryLasting(2400, 1, otp.Leg{Mode: "SUBWAY", Route: "b"}),
		}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Legs[0].Route != "b" {
		t.Errorf("first route = %s, want b", itineraries[0].Legs[0].Route)
	}
}

func checkRankFiveMinutesFasterRankedAhead(t *testing.T) {
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{
			itineraryLasting(2100, 2, otp.Leg{Mode: "BUS", Route: "a"}),
			itineraryLasting(2400, 1, otp.Leg{Mode: "SUBWAY", Route: "b"}),
		}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Legs[0].Route != "a" {
		t.Errorf("first route = %s, want a", itineraries[0].Legs[0].Route)
	}
}

func checkRankRentalFourMinutesFasterRankedBehind(t *testing.T) {
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{
			itineraryLasting(2160, 0, otp.Leg{Mode: "WALK"}, otp.Leg{Mode: "BICYCLE", RentedBike: true},
				otp.Leg{Mode: "WALK"}),
			itineraryLasting(2400, 0, otp.Leg{Mode: "SUBWAY", Route: "2"}),
		}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Legs[0].Mode != "SUBWAY" {
		t.Errorf("first mode = %s, want SUBWAY", itineraries[0].Legs[0].Mode)
	}
}

func checkRankDepartureWaitCountedInTotal(t *testing.T) {
	// 5분 뒤 출발하는 40분(총 45분)보다 지금 출발하는 43분이 앞선다.
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{
			itineraryBetween("2026-09-14T14:05:00+09:00", "2026-09-14T14:45:00+09:00",
				otp.Leg{Mode: "SUBWAY", Route: "a"}),
			itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:43:00+09:00",
				otp.Leg{Mode: "SUBWAY", Route: "b"}),
		}, nil
	}}
	planner := &Planner{OTP: fake, Now: func() time.Time { return time.Date(2026, 9, 14, 14, 0, 0, 0, kst) }}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Legs[0].Route != "b" {
		t.Errorf("first route = %s, want b", itineraries[0].Legs[0].Route)
	}
}

func checkRankOverThirtyMinutesSlowerDropped(t *testing.T) {
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{
			itineraryLasting(7320, 0, otp.Leg{Mode: "BICYCLE", RentedBike: true}),
			itineraryLasting(2280, 0, otp.Leg{Mode: "SUBWAY", Route: "2"}),
			itineraryLasting(3600, 1, otp.Leg{Mode: "BUS", Route: "x"}),
		}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 2 || itineraries[0].DurationSeconds != 2280 || itineraries[1].DurationSeconds != 3600 {
		t.Errorf("itineraries = %+v, want durations 2280, 3600", itineraries)
	}
}

func TestDedupe(t *testing.T) {
	t.Run("depart_same_legs_keeps_earliest_start", func(t *testing.T) {
		bus := otp.Leg{Mode: "BUS", Route: "402", FromName: "서울역", ToName: "강남역"}
		fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
			return []otp.Itinerary{
				itineraryBetween("2026-09-14T14:02:00+09:00", "2026-09-14T14:41:00+09:00", bus),
				itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:39:00+09:00", bus),
				itineraryBetween("2026-09-14T14:01:00+09:00", "2026-09-14T14:40:00+09:00", bus),
				itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:50:00+09:00",
					otp.Leg{Mode: "SUBWAY", Route: "4", FromName: "서울역", ToName: "사당"}),
			}, nil
		}}
		itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
		if err != nil {
			t.Fatal(err)
		}
		if len(itineraries) != 2 || itineraries[0].Start != "2026-09-14T14:00:00+09:00" ||
			itineraries[0].Legs[0].Route != "402" {
			t.Errorf("itineraries = %+v, want 402 starting 2026-09-14T14:00:00+09:00 and the subway", itineraries)
		}
	})

	t.Run("arrive_by_same_legs_keeps_latest_start", func(t *testing.T) {
		bus := otp.Leg{Mode: "BUS", Route: "402", FromName: "서울역", ToName: "강남역"}
		fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
			return []otp.Itinerary{
				itineraryBetween("2026-10-05T08:20:00+09:00", "2026-10-05T08:50:00+09:00", bus),
				itineraryBetween("2026-10-05T08:30:00+09:00", "2026-10-05T08:55:00+09:00", bus),
			}, nil
		}}
		arrive := time.Date(2026, 10, 5, 9, 0, 0, 0, kst)
		planner := &Planner{OTP: fake, Now: func() time.Time { return time.Date(2026, 10, 5, 7, 0, 0, 0, kst) }}
		itineraries, err := planner.Plan(context.Background(),
			PlanRequest{Origin: seoul, Destination: gangnam, Arrive: &arrive})
		if err != nil || len(itineraries) != 1 || itineraries[0].Start != "2026-10-05T08:30:00+09:00" {
			t.Errorf("itineraries = %+v, err = %v, want one starting 2026-10-05T08:30:00+09:00", itineraries, err)
		}
	})
}

func TestSetDepartIn(t *testing.T) {
	t.Run("future_depart_no_departure_wait", func(t *testing.T) {
		fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
			return []otp.Itinerary{itineraryBetween("2026-09-14T15:05:00+09:00", "2026-09-14T15:35:00+09:00",
				otp.Leg{Mode: "SUBWAY", Route: "4"})}, nil
		}}
		depart := time.Date(2026, 9, 14, 15, 0, 0, 0, kst)
		planner := &Planner{OTP: fake, Now: func() time.Time { return time.Date(2026, 9, 14, 14, 0, 0, 0, kst) }}
		itineraries, err := planner.Plan(context.Background(),
			PlanRequest{Origin: seoul, Destination: gangnam, Depart: &depart})
		if err != nil || itineraries[0].DepartInSeconds != 0 {
			t.Errorf("itineraries = %+v, err = %v, want DepartInSeconds 0", itineraries, err)
		}
	})

	t.Run("arrive_by_no_departure_wait", func(t *testing.T) {
		fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
			return []otp.Itinerary{itineraryBetween("2026-10-05T08:30:00+09:00", "2026-10-05T09:00:00+09:00",
				otp.Leg{Mode: "SUBWAY", Route: "4"})}, nil
		}}
		arrive := time.Date(2026, 10, 5, 9, 0, 0, 0, kst)
		planner := &Planner{OTP: fake, Now: func() time.Time { return time.Date(2026, 10, 5, 7, 0, 0, 0, kst) }}
		itineraries, err := planner.Plan(context.Background(),
			PlanRequest{Origin: seoul, Destination: gangnam, Arrive: &arrive})
		if err != nil || itineraries[0].DepartInSeconds != 0 {
			t.Errorf("itineraries = %+v, err = %v, want DepartInSeconds 0", itineraries, err)
		}
	})
}
