package route

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// platformSubwayOTP 는 모든 요청에 승강장에서 바로 타고 내리는 14:05~14:35 4호선 여정을 돌려준다.
func platformSubwayOTP() *fakeOTP {
	return &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:05:00+09:00", "2026-09-14T14:35:00+09:00",
			otp.Leg{Mode: "SUBWAY", Route: "4호선", TransitLeg: true,
				Start: "2026-09-14T14:05:00+09:00", End: "2026-09-14T14:35:00+09:00"})}, nil
	}}
}

type planAtFunc func(t *testing.T, fake *fakeOTP, request PlanRequest) otp.Itinerary

func newStationSlackPlanAt() planAtFunc {
	now := func() time.Time { return time.Date(2026, 9, 14, 14, 0, 0, 0, kst) }
	return func(t *testing.T, fake *fakeOTP, request PlanRequest) otp.Itinerary {
		t.Helper()
		planner := &Planner{OTP: fake, Now: now}
		planner.SetStations(
			[]otp.Station{seoulStation, {ID: "seoul:ST_강남", Name: "강남", Latitude: 37.4979, Longitude: 127.0276}},
		)
		itineraries, err := planner.Plan(context.Background(), request)
		if err != nil || len(itineraries) != 1 {
			t.Fatalf("itineraries = %+v, err = %v, want 1", itineraries, err)
		}
		return itineraries[0]
	}
}

func TestApplyStationSlack(t *testing.T) {
	seoulStationName := Point{Latitude: 37.55407, Longitude: 126.97070, Name: "서울역"}
	planAt := newStationSlackPlanAt()

	t.Run("anchored_origin_platform_boarding_starts_entry_earlier", func(t *testing.T) {
		checkApplyStationSlackOriginPlatformBoardingStartsEarlier(t, planAt, seoulStationName)
	})

	t.Run("anchored_destination_platform_alighting_ends_exit_later", func(t *testing.T) {
		checkApplyStationSlackDestinationPlatformAlightingEndsLater(t, planAt, seoulStationName)
	})

	t.Run("anchored_destination_walking_out_unchanged", func(t *testing.T) {
		checkApplyStationSlackDestinationWalkingOutUnchanged(t, planAt, seoulStationName)
	})

	t.Run("anchored_origin_walking_to_bus_unchanged", func(t *testing.T) {
		checkApplyStationSlackOriginWalkingToBusUnchanged(t, planAt, seoulStationName)
	})

	t.Run("anchored_origin_without_transit_shifted_to_request_time", func(t *testing.T) {
		checkApplyStationSlackOriginWithoutTransitShifted(t, planAt, seoulStationName)
	})

	t.Run("arrive_by_anchored_origin_without_transit_unchanged", func(t *testing.T) {
		checkApplyStationSlackArriveByOriginWithoutTransitUnchanged(t, planAt, seoulStationName)
	})

	t.Run("walk_locked_segment_not_anchored", func(t *testing.T) {
		checkApplyStationSlackWalkLockedSegmentNotAnchored(t, planAt, seoulStationName)
	})
}

func checkApplyStationSlackOriginPlatformBoardingStartsEarlier(t *testing.T, planAt planAtFunc,
	seoulStationName Point) {
	got := planAt(t, platformSubwayOTP(), PlanRequest{Origin: seoulStationName, Destination: gangnam})
	if got.Start != "2026-09-14T14:03:00+09:00" || got.End != "2026-09-14T14:35:00+09:00" ||
		got.DurationSeconds != 1920 || got.Legs[0].Start != "2026-09-14T14:05:00+09:00" {
		t.Errorf("Start, End, DurationSeconds, leg Start = %s, %s, %v, %s, "+
			"want 2026-09-14T14:03:00+09:00, 2026-09-14T14:35:00+09:00, 1920, 2026-09-14T14:05:00+09:00",
			got.Start, got.End, got.DurationSeconds, got.Legs[0].Start)
	}
}

func checkApplyStationSlackDestinationPlatformAlightingEndsLater(t *testing.T, planAt planAtFunc,
	seoulStationName Point) {
	got := planAt(t, platformSubwayOTP(), PlanRequest{Origin: gangnam, Destination: seoulStationName})
	if got.End != "2026-09-14T14:36:00+09:00" || got.DurationSeconds != 1860 {
		t.Errorf("End, Duration = %s, %v, want 2026-09-14T14:36:00+09:00, 1860", got.End, got.DurationSeconds)
	}
}

func checkApplyStationSlackDestinationWalkingOutUnchanged(t *testing.T, planAt planAtFunc, seoulStationName Point) {
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:05:00+09:00", "2026-09-14T14:38:00+09:00",
			otp.Leg{Mode: "BUS", Route: "401", TransitLeg: true, Start: "2026-09-14T14:05:00+09:00",
				End: "2026-09-14T14:35:00+09:00"},
			otp.Leg{Mode: "WALK", ToName: "서울 9-1번 출구", Start: "2026-09-14T14:35:00+09:00",
				End: "2026-09-14T14:38:00+09:00"})}, nil
	}}
	got := planAt(t, fake, PlanRequest{Origin: gangnam, Destination: seoulStationName})
	if got.End != "2026-09-14T14:38:00+09:00" || got.DurationSeconds != 1980 {
		t.Errorf("End, Duration = %s, %v, want 2026-09-14T14:38:00+09:00, 1980", got.End, got.DurationSeconds)
	}
}

func checkApplyStationSlackOriginWalkingToBusUnchanged(t *testing.T, planAt planAtFunc, seoulStationName Point) {
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:02:00+09:00", "2026-09-14T14:40:00+09:00",
			otp.Leg{Mode: "WALK", FromName: "서울 4번 출구", Start: "2026-09-14T14:02:00+09:00",
				End: "2026-09-14T14:08:00+09:00"},
			otp.Leg{Mode: "BUS", Route: "401", TransitLeg: true, Start: "2026-09-14T14:10:00+09:00",
				End: "2026-09-14T14:40:00+09:00"})}, nil
	}}
	got := planAt(t, fake, PlanRequest{Origin: seoulStationName, Destination: gangnam})
	if got.Start != "2026-09-14T14:02:00+09:00" || got.DurationSeconds != 2280 {
		t.Errorf("Start, Duration = %s, %v, want 2026-09-14T14:02:00+09:00, 2280", got.Start, got.DurationSeconds)
	}
}

func checkApplyStationSlackOriginWithoutTransitShifted(t *testing.T, planAt planAtFunc, seoulStationName Point) {
	// OTP 요청 시각이 진입 2분만큼 밀려 14:02 에 걷기 시작하는 여정이 오면, 지금(14:00) 출발로 되돌린다.
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:02:00+09:00", "2026-09-14T14:32:00+09:00",
			otp.Leg{Mode: "WALK", FromName: "서울 9번 출구", Start: "2026-09-14T14:02:00+09:00",
				End: "2026-09-14T14:05:00+09:00"},
			otp.Leg{Mode: "BICYCLE", Start: "2026-09-14T14:05:00+09:00", End: "2026-09-14T14:32:00+09:00"})}, nil
	}}
	got := planAt(t, fake, PlanRequest{Origin: seoulStationName, Destination: gangnam})
	if got.Start != "2026-09-14T14:00:00+09:00" || got.End != "2026-09-14T14:30:00+09:00" ||
		got.DurationSeconds != 1800 || got.Legs[0].Start != "2026-09-14T14:00:00+09:00" ||
		got.Legs[1].End != "2026-09-14T14:30:00+09:00" {
		t.Errorf("itinerary = %+v, want every time two minutes earlier", got)
	}
}

func checkApplyStationSlackArriveByOriginWithoutTransitUnchanged(t *testing.T, planAt planAtFunc,
	seoulStationName Point) {
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:40:00+09:00", "2026-09-14T15:00:00+09:00",
			otp.Leg{Mode: "WALK", Start: "2026-09-14T14:40:00+09:00", End: "2026-09-14T15:00:00+09:00"})}, nil
	}}
	arrive := time.Date(2026, 9, 14, 15, 0, 0, 0, kst)
	got := planAt(t, fake, PlanRequest{Origin: seoulStationName, Destination: gangnam, Arrive: &arrive})
	if got.Start != "2026-09-14T14:40:00+09:00" || got.End != "2026-09-14T15:00:00+09:00" ||
		got.Legs[0].Start != "2026-09-14T14:40:00+09:00" {
		t.Errorf("itinerary = %+v, want times unchanged", got)
	}
}

func checkApplyStationSlackWalkLockedSegmentNotAnchored(t *testing.T, planAt planAtFunc, seoulStationName Point) {
	// 도보 고정 구간은 역이라도 좌표로 찾으므로 대중교통 없는 후보도 앞당기지 않는다.
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:05:00+09:00", "2026-09-14T14:35:00+09:00",
			otp.Leg{Mode: "WALK", Start: "2026-09-14T14:05:00+09:00", End: "2026-09-14T14:35:00+09:00"})}, nil
	}}
	destination := Point{Latitude: 37.4979, Longitude: 127.0276, Name: "강남역 2호선"}
	got := planAt(t, fake, PlanRequest{Origin: seoulStationName, Destination: destination,
		Modes: []SegmentMode{ModeWalk}})
	if got.Start != "2026-09-14T14:05:00+09:00" || got.End != "2026-09-14T14:35:00+09:00" || got.DurationSeconds != 1800 {
		t.Errorf("Start, End, Duration = %s, %s, %v, want 2026-09-14T14:05:00+09:00, 2026-09-14T14:35:00+09:00, 1800",
			got.Start, got.End, got.DurationSeconds)
	}
}

func TestEntryDepart(t *testing.T) {
	now := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	// OTP 처럼 요청 시각(없으면 지금) 3분 뒤 승강장에서 타는 30분 지하철을 돌려준다.
	departingOTP := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		departure := now
		if request.Depart != nil {
			departure = *request.Depart
		}
		start := departure.Add(3 * time.Minute).Format(time.RFC3339)
		end := departure.Add(33 * time.Minute).Format(time.RFC3339)
		return []otp.Itinerary{itineraryBetween(start, end,
			otp.Leg{Mode: "SUBWAY", Route: "4호선", TransitLeg: true, Start: start, End: end})}, nil
	}}
	planner := &Planner{OTP: departingOTP, Now: func() time.Time { return now }}
	planner.SetStations([]otp.Station{seoulStation})
	origin := Point{Latitude: 37.55407, Longitude: 126.97070, Name: "서울역"}

	t.Run("now_request_pushed_by_entry", func(t *testing.T) {
		// 14:02 요청 → 14:05 탑승 → 출입구 출발 14:03
		itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: origin, Destination: gangnam})
		if err != nil {
			t.Fatal(err)
		}
		if itineraries[0].Start != "2026-09-14T14:03:00+09:00" {
			t.Errorf("Start = %s, want 2026-09-14T14:03:00+09:00", itineraries[0].Start)
		}
	})

	t.Run("future_depart_pushed_by_entry", func(t *testing.T) {
		// 14:30 출발 → 14:32 요청 → 14:35 탑승 → 출입구 출발 14:33
		depart := time.Date(2026, 9, 14, 14, 30, 0, 0, kst)
		itineraries, err := planner.Plan(context.Background(),
			PlanRequest{Origin: origin, Destination: gangnam, Depart: &depart})
		if err != nil {
			t.Fatal(err)
		}
		if itineraries[0].Start != "2026-09-14T14:33:00+09:00" {
			t.Errorf("Start = %s, want 2026-09-14T14:33:00+09:00", itineraries[0].Start)
		}
	})
}
