package route

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// trip 은 14:00 에 떠나 minutes 분 걸리는 여정이다. 이름은 첫 leg 의 Route 에 둔다.
func trip(name string, minutes, transfers int, walkMeters float64, modes ...string) otp.Itinerary {
	start := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	itinerary := itineraryBetween(start.Format(time.RFC3339),
		start.Add(time.Duration(minutes)*time.Minute).Format(time.RFC3339))
	itinerary.Transfers, itinerary.WalkDistanceMeters = transfers, walkMeters
	for _, mode := range modes {
		itinerary.Legs = append(itinerary.Legs, otp.Leg{Mode: mode, RentedBike: mode == "BICYCLE",
			TransitLeg: mode == "BUS" || mode == "SUBWAY"})
	}
	itinerary.Legs[0].Route = name
	return itinerary
}

// tripAt 은 start 에 떠나는 trip 이다. 출발 시각을 지정한 요청에는 늦게 떠나 짧게 걸리는 여정이 섞인다.
func tripAt(start, name string, minutes, transfers int, walkMeters float64, modes ...string) otp.Itinerary {
	itinerary := trip(name, minutes, transfers, walkMeters, modes...)
	departs, _ := time.Parse(time.RFC3339, start)
	itinerary.Start = start
	itinerary.End = departs.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339)
	return itinerary
}

// listed 는 목록에 나온 여정의 이름과 이름표다.
type listed struct {
	name   string
	labels []string
}

type chooseCase struct {
	name       string
	mode       SegmentMode
	candidates []otp.Itinerary
	want       []listed
}

func runChooseCases(t *testing.T, cases []chooseCase) {
	depart := time.Date(2026, 9, 14, 8, 0, 0, 0, kst)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			checkListed(t, testCase.candidates, PlanRequest{Modes: []SegmentMode{testCase.mode}, Depart: &depart},
				testCase.want)
		})
	}
}

// checkListed 는 OTP 가 어떤 탐색에도 candidates 를 줄 때 08:00 에 부른 Plan 의 목록이 want 순서와 이름표대로인지 본다.
func checkListed(t *testing.T, candidates []otp.Itinerary, request PlanRequest, want []listed) {
	t.Helper()
	planner := &Planner{
		OTP: &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) { return slices.Clone(candidates), nil }},
		Now: func() time.Time { return time.Date(2026, 9, 14, 8, 0, 0, 0, kst) },
	}
	request.Origin, request.Destination = seoul, gangnam
	got, err := planner.Plan(context.Background(), request)
	if err != nil || len(got) != len(want) {
		t.Fatalf("itineraries = %+v, err = %v, want %v", got, err, want)
	}
	for i, expected := range want {
		if got[i].Legs[0].Route != expected.name || !slices.Equal(got[i].Labels, expected.labels) {
			t.Errorf("itineraries[%d] = %s %v, want %s %v",
				i, got[i].Legs[0].Route, got[i].Labels, expected.name, expected.labels)
		}
	}
}

func TestChoose(t *testing.T) {
	runChooseCases(t, []chooseCase{
		{"same_vehicle_more_than_ten_minutes_later_dropped", ModeSubway, []otp.Itinerary{
			trip("fast", 30, 0, 900, "SUBWAY"),
			trip("less_walk", 40, 0, 300, "SUBWAY"),
			trip("late", 41, 0, 100, "SUBWAY"),
		}, []listed{{"fast", []string{"fastest", "fewest_transfers"}}, {"less_walk", []string{"least_walking"}}}},
		{"fewest_transfers_may_arrive_later", ModeSubway, []otp.Itinerary{
			trip("fast", 30, 2, 300, "SUBWAY"),
			trip("direct", 55, 0, 900, "SUBWAY"),
		}, []listed{{"fast", []string{"fastest", "least_walking"}}, {"direct", []string{"fewest_transfers"}}}},
		{"rental_bike_mix_only_fastest", ModeAny, []otp.Itinerary{
			trip("bike_mix", 20, 0, 100, "BICYCLE", "SUBWAY"),
			trip("subway", 25, 1, 600, "SUBWAY"),
		}, []listed{{"bike_mix", []string{"fastest"}}, {"subway", []string{"fewest_transfers", "least_walking"}}}},
		{"other_vehicles_not_listed_separately", ModeAny, []otp.Itinerary{
			trip("subway", 20, 0, 300, "SUBWAY"),
			trip("bus", 25, 1, 400, "BUS"),
			trip("bike", 22, 0, 100, "BICYCLE"),
			trip("walk", 28, 0, 2000, "WALK"),
		}, []listed{{"subway", []string{"fastest", "fewest_transfers", "least_walking"}}}},
		{"locked_walk_keeps_all_but_slow_without_labels", ModeWalk, []otp.Itinerary{
			trip("a", 70, 0, 4000, "WALK"),
			trip("b", 100, 0, 4500, "WALK"),
			trip("slow", 101, 0, 5000, "WALK"),
		}, []listed{{"a", nil}, {"b", nil}}},
	})
}

func TestChooseFewestTransfers(t *testing.T) {
	runChooseCases(t, []chooseCase{
		{"over_thirty_minutes_slower_dropped", ModeSubway, []otp.Itinerary{
			trip("fast", 30, 1, 300, "SUBWAY"),
			trip("direct", 61, 0, 900, "SUBWAY"),
		}, []listed{{"fast", []string{"fastest", "fewest_transfers", "least_walking"}}}},
		{"slow_direct_dropped_when_listed_bus_is_direct", ModeAny, []otp.Itinerary{
			trip("bike", 20, 0, 0, "BICYCLE"),
			trip("subway", 52, 0, 300, "SUBWAY"),
			trip("bus", 55, 0, 100, "BUS"),
		}, []listed{{"bike", []string{"fastest"}}, {"bus", []string{"fewest_transfers", "least_walking"}}}},
		{"listed_direct_walking_less_takes_least_walking", ModeAny, []otp.Itinerary{
			trip("fast", 20, 1, 900, "SUBWAY"),
			trip("mixed", 25, 1, 300, "BUS", "SUBWAY"),
			trip("direct", 45, 0, 100, "BUS"),
		}, []listed{{"fast", []string{"fastest"}}, {"direct", []string{"fewest_transfers", "least_walking"}}}},
		{"listed_later_direct_takes_fastest", ModeAny, []otp.Itinerary{
			tripAt("2026-09-14T08:30:00+09:00", "early", 32, 1, 300, "SUBWAY"),
			tripAt("2026-09-14T08:45:00+09:00", "direct", 28, 0, 200, "SUBWAY"),
		}, []listed{{"direct", []string{"fastest", "fewest_transfers", "least_walking"}}}},
		{"slow_direct_does_not_hide_quick_direct", ModeTransit, []otp.Itinerary{
			tripAt("2026-09-14T08:31:00+09:00", "fast", 35, 1, 100, "BUS", "SUBWAY"),
			tripAt("2026-09-14T08:30:00+09:00", "slow", 70, 0, 300, "BUS", "SUBWAY"),
			tripAt("2026-09-14T09:20:00+09:00", "late", 36, 0, 300, "BUS", "SUBWAY"),
		}, []listed{{"late", []string{"fewest_transfers"}}, {"fast", []string{"fastest", "least_walking"}}}},
		{"rental_bike_mix_when_no_other_transit", ModeAny, []otp.Itinerary{
			trip("fast", 30, 1, 300, "BICYCLE", "SUBWAY"),
			trip("direct", 35, 0, 100, "BICYCLE", "SUBWAY"),
		}, []listed{{"fast", []string{"fastest"}}, {"direct", []string{"fewest_transfers", "least_walking"}}}},
	})
}

func TestLatenessSeconds(t *testing.T) {
	t.Run("arrive_by_drops_subway_leaving_ten_minutes_earlier", func(t *testing.T) {
		late, early := trip("late", 30, 0, 900, "SUBWAY"), trip("early", 41, 0, 100, "SUBWAY")
		late.Start, late.End = "2026-09-14T14:20:00+09:00", "2026-09-14T14:50:00+09:00"
		early.Start, early.End = "2026-09-14T14:09:00+09:00", "2026-09-14T14:50:00+09:00"
		arrive := time.Date(2026, 9, 14, 15, 0, 0, 0, kst)
		checkListed(t, []otp.Itinerary{late, early}, PlanRequest{Modes: []SegmentMode{ModeAny}, Arrive: &arrive},
			[]listed{{"late", []string{"fastest", "fewest_transfers", "least_walking"}}})
	})
}
