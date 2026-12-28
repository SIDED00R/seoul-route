package route

import (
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

type chooseCase struct {
	name       string
	mode       SegmentMode
	candidates []otp.Itinerary
	want       map[string][]string // 돌려준 여정의 이름 → 이름표
}

func runChooseCases(t *testing.T, cases []chooseCase) {
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := choose(testCase.candidates, PlanRequest{Modes: []SegmentMode{testCase.mode}})
			checkLabels(t, got, testCase.want)
		})
	}
}

func TestChoose(t *testing.T) {
	runChooseCases(t, []chooseCase{
		{"same_vehicle_more_than_ten_minutes_later_dropped", ModeSubway, []otp.Itinerary{
			trip("fast", 30, 0, 900, "SUBWAY"),
			trip("less_walk", 40, 0, 300, "SUBWAY"),
			trip("late", 41, 0, 100, "SUBWAY"),
		}, map[string][]string{"fast": {labelFastest, labelFewestTransfers}, "less_walk": {labelLeastWalking}}},
		{"fewest_transfers_may_arrive_later", ModeSubway, []otp.Itinerary{
			trip("fast", 30, 2, 300, "SUBWAY"),
			trip("direct", 55, 0, 900, "SUBWAY"),
		}, map[string][]string{"fast": {labelFastest, labelLeastWalking}, "direct": {labelFewestTransfers}}},
		{"rental_bike_mix_only_fastest", ModeAny, []otp.Itinerary{
			trip("bike_mix", 20, 0, 100, "BICYCLE", "SUBWAY"),
			trip("subway", 25, 1, 600, "SUBWAY"),
		}, map[string][]string{
			"bike_mix": {labelFastest}, "subway": {labelFewestTransfers, labelLeastWalking, labelSubwayOnly}}},
		{"locked_walk_keeps_all_without_labels", ModeWalk, []otp.Itinerary{
			trip("a", 70, 0, 4000, "WALK"),
			trip("b", 80, 0, 4500, "WALK"),
		}, map[string][]string{"a": nil, "b": nil}},
	})
}

func TestChooseSingleVehicles(t *testing.T) {
	runChooseCases(t, []chooseCase{
		{"slow_bike_and_long_walk_dropped_slow_bus_kept", ModeAny, []otp.Itinerary{
			trip("subway", 20, 0, 300, "SUBWAY"),
			trip("bus", 55, 1, 400, "BUS"),
			trip("bike", 51, 0, 100, "BICYCLE"),
			trip("walk", 61, 0, 4000, "WALK"),
		}, map[string][]string{
			"subway": {labelFastest, labelFewestTransfers, labelLeastWalking, labelSubwayOnly}, "bus": {labelBusOnly}}},
		{"hour_walk_kept", ModeAny, []otp.Itinerary{
			trip("subway", 20, 0, 300, "SUBWAY"),
			trip("walk", 60, 0, 4000, "WALK"),
		}, map[string][]string{
			"subway": {labelFastest, labelFewestTransfers, labelLeastWalking, labelSubwayOnly}, "walk": {labelWalkOnly}}},
		{"listed_bus_walking_less_takes_least_walking", ModeAny, []otp.Itinerary{
			trip("subway", 20, 0, 900, "SUBWAY"),
			trip("mixed", 25, 1, 300, "BUS", "SUBWAY"),
			trip("bus", 50, 1, 100, "BUS"),
		}, map[string][]string{
			"subway": {labelFastest, labelFewestTransfers, labelSubwayOnly}, "bus": {labelLeastWalking, labelBusOnly}}},
	})
}

func TestChooseFewestTransfers(t *testing.T) {
	runChooseCases(t, []chooseCase{
		{"over_thirty_minutes_slower_dropped", ModeSubway, []otp.Itinerary{
			trip("fast", 30, 1, 300, "SUBWAY"),
			trip("direct", 61, 0, 900, "SUBWAY"),
		}, map[string][]string{"fast": {labelFastest, labelFewestTransfers, labelLeastWalking}}},
		{"slow_subway_dropped_when_listed_bus_is_direct", ModeAny, []otp.Itinerary{
			trip("mixed", 20, 1, 300, "BUS", "SUBWAY"),
			trip("subway", 25, 1, 300, "SUBWAY"),
			trip("direct", 55, 0, 300, "SUBWAY"),
			trip("bus", 70, 0, 300, "BUS"),
		}, map[string][]string{"mixed": {labelFastest, labelLeastWalking}, "subway": {labelSubwayOnly},
			"bus": {labelFewestTransfers, labelBusOnly}}},
		{"slow_direct_does_not_hide_quick_direct", ModeTransit, []otp.Itinerary{
			tripAt("2026-09-14T08:31:00+09:00", "fast", 35, 1, 100, "BUS", "SUBWAY"),
			tripAt("2026-09-14T08:30:00+09:00", "slow", 70, 0, 300, "BUS", "SUBWAY"),
			tripAt("2026-09-14T09:20:00+09:00", "late", 36, 0, 300, "BUS", "SUBWAY"),
		}, map[string][]string{"fast": {labelFastest, labelLeastWalking}, "late": {labelFewestTransfers}}},
		{"rental_bike_mix_when_no_other_transit", ModeAny, []otp.Itinerary{
			trip("fast", 30, 1, 300, "BICYCLE", "SUBWAY"),
			trip("direct", 35, 0, 100, "BICYCLE", "SUBWAY"),
		}, map[string][]string{"fast": {labelFastest}, "direct": {labelFewestTransfers, labelLeastWalking}}},
	})
}

func TestChooseTwice(t *testing.T) {
	runChooseCases(t, []chooseCase{
		{"quicker_subway_listed_later_takes_subway_only", ModeAny, []otp.Itinerary{
			tripAt("2026-09-14T08:30:00+09:00", "early", 32, 1, 300, "SUBWAY"),
			tripAt("2026-09-14T08:45:00+09:00", "direct", 28, 0, 200, "SUBWAY"),
		}, map[string][]string{"direct": {labelFastest, labelFewestTransfers, labelLeastWalking, labelSubwayOnly}}},
	})
}

func TestChooseWalkOnly(t *testing.T) {
	t.Run("stay_not_counted_in_hour_walk", func(t *testing.T) {
		walk := trip("walk", 70, 0, 800, "WALK", "WALK")
		walk.Legs[0].StayVia, walk.Legs[0].StaySeconds = 1, 3600
		got := choose([]otp.Itinerary{walk}, PlanRequest{Modes: []SegmentMode{ModeAny, ModeAny}})
		checkLabels(t, got, map[string][]string{"walk": {labelFastest, labelWalkOnly}})
	})
}

func TestLateness(t *testing.T) {
	t.Run("arrive_by_drops_subway_leaving_ten_minutes_earlier", func(t *testing.T) {
		late, early := trip("late", 30, 0, 900, "SUBWAY"), trip("early", 41, 0, 100, "SUBWAY")
		late.Start, late.End = "2026-09-14T14:20:00+09:00", "2026-09-14T14:50:00+09:00"
		early.Start, early.End = "2026-09-14T14:09:00+09:00", "2026-09-14T14:50:00+09:00"
		arrive := time.Date(2026, 9, 14, 15, 0, 0, 0, kst)
		got := choose([]otp.Itinerary{late, early}, PlanRequest{Modes: []SegmentMode{ModeAny}, Arrive: &arrive})
		checkLabels(t, got, map[string][]string{
			"late": {labelFastest, labelFewestTransfers, labelLeastWalking, labelSubwayOnly}})
	})
}

func checkLabels(t *testing.T, got []otp.Itinerary, want map[string][]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("got %d itineraries, want %d", len(got), len(want))
	}
	for _, itinerary := range got {
		name := itinerary.Legs[0].Route
		if labels, ok := want[name]; !ok || !slices.Equal(itinerary.Labels, labels) {
			t.Errorf("%s labels = %v, want %v (listed %v)", name, itinerary.Labels, labels, ok)
		}
	}
}
