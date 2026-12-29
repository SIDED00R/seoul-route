package route

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// walkable 은 seoul 에서 직선 약 2.2km 떨어진 곳이다.
var walkable = Point{Latitude: seoul.Latitude + 0.02, Longitude: seoul.Longitude}

func TestPlanSingle(t *testing.T) {
	t.Run("each_label_found_by_its_own_search", checkPlanSingleEachLabelFoundByItsOwnSearch)

	t.Run("walk_faster_than_bike_takes_fastest", checkPlanSingleWalkFasterThanBike)

	t.Run("route_found_only_by_walk_or_bike_search_returned", checkPlanSingleFoundOnlyByWalkOrBikeSearch)

	t.Run("arrive_by_anchored_destination_candidates_reach_exit_on_time", checkPlanSingleArriveByAnchoredDestination)
}

// answerByVariant 는 singleVariants 의 탐색마다 다른 여정 하나를 돌려준다.
func answerByVariant(request otp.Request) ([]otp.Itinerary, error) {
	bus := otp.Leg{Mode: "BUS", Route: "402", TransitLeg: true}
	subway := otp.Leg{Mode: "SUBWAY", Route: "서울4호선", TransitLeg: true}
	if request.WalkReluctance > 0 {
		return []otp.Itinerary{itineraryLasting(36*60, 1, bus, subway, bus)}, nil
	}
	var answer otp.Itinerary
	switch modes := request.Modes; {
	case modes.Only && len(modes.Direct) == 1:
		answer = itineraryLasting(50*60, 0, otp.Leg{Mode: "WALK"})
	case modes.Only:
		answer = itineraryLasting(45*60, 0, otp.Leg{Mode: "BICYCLE", RentedBike: true})
	case !modes.TransitOnly:
		answer = itineraryLasting(30*60, 1, bus, subway)
	case modes.Transit.Modes[0].Mode == "SUBWAY":
		answer = itineraryLasting(38*60, 0, subway)
	default:
		answer = itineraryLasting(44*60, 0, bus)
	}
	answer.WalkDistanceMeters = 500
	return []otp.Itinerary{answer}, nil
}

func checkPlanSingleEachLabelFoundByItsOwnSearch(t *testing.T) {
	itineraries, err := (&Planner{OTP: &fakeOTP{answer: answerByVariant}}).Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: walkable})
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 3 {
		t.Fatalf("itineraries = %+v, want 3", itineraries)
	}
	for i, want := range []struct {
		label           string
		durationSeconds float64
	}{{"fastest", 1800}, {"fewest_transfers", 2280}, {"least_walking", 2160}} {
		got := itineraries[i]
		if !slices.Equal(got.Labels, []string{want.label}) || got.DurationSeconds != want.durationSeconds {
			t.Errorf("itineraries[%d] labels, duration = %v, %v, want %s, %v",
				i, got.Labels, got.DurationSeconds, want.label, want.durationSeconds)
		}
	}
}

func checkPlanSingleWalkFasterThanBike(t *testing.T) {
	bike := itineraryLasting(768, 0, otp.Leg{Mode: "BICYCLE", RentedBike: true})
	walk := itineraryLasting(660, 0, otp.Leg{Mode: "WALK"})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		switch {
		case request.Modes.TransitOnly:
			return nil, otp.ErrNoRoute
		case request.Modes.Only && len(request.Modes.Direct) == 1:
			return []otp.Itinerary{walk}, nil
		default: // 첫 탐색도 따릉이만 준다
			return []otp.Itinerary{bike}, nil
		}
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), PlanRequest{Origin: seoul, Destination: walkable})
	if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Mode != "WALK" ||
		!slices.Equal(itineraries[0].Labels, []string{"fastest"}) {
		t.Errorf("itineraries = %+v, err = %v, want only the walk labeled fastest", itineraries, err)
	}
}

func checkPlanSingleFoundOnlyByWalkOrBikeSearch(t *testing.T) {
	cases := []struct {
		mode        string
		directCount int // 전용 탐색의 Direct 수단 수. 따릉이 탐색에는 걷기가 함께 들어 있다
	}{{"WALK", 1}, {"BICYCLE", 2}}
	for _, testCase := range cases {
		fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
			if !request.Modes.Only || len(request.Modes.Direct) != testCase.directCount {
				return nil, otp.ErrNoRoute
			}
			return []otp.Itinerary{itineraryLasting(3000, 0,
				otp.Leg{Mode: testCase.mode, RentedBike: testCase.mode == "BICYCLE"})}, nil
		}}
		itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(),
			PlanRequest{Origin: seoul, Destination: walkable})
		if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Mode != testCase.mode {
			t.Errorf("%s: itineraries = %+v, err = %v, want the one route", testCase.mode, itineraries, err)
		}
	}
}

func checkPlanSingleArriveByAnchoredDestination(t *testing.T) {
	arrive := time.Date(2026, 10, 5, 9, 0, 0, 0, kst)
	// OTP 처럼 도착 제한 시각에 닿는 여정을 돌려준다. 지하철 도착은 승강장이라 이탈 1분 앞당겨 요청해야 제시각에 나온다.
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		end := request.Arrive.Format(time.RFC3339)
		start := request.Arrive.Add(-30 * time.Minute).Format(time.RFC3339)
		walkStart := request.Arrive.Add(-3 * time.Minute).Format(time.RFC3339)
		subway := itineraryBetween(start, end,
			otp.Leg{Mode: "SUBWAY", Route: "서울4호선", TransitLeg: true, Start: start, End: end})
		subway.WalkDistanceMeters = 500
		switch {
		case request.Modes.Only || request.WalkReluctance > 0:
			return nil, otp.ErrNoRoute
		case request.Modes.TransitOnly && request.Modes.Transit.Modes[0].Mode == "SUBWAY":
			return []otp.Itinerary{subway}, nil
		case request.Modes.TransitOnly:
			bus := itineraryBetween(start, end,
				otp.Leg{Mode: "BUS", Route: "401", TransitLeg: true, Start: start, End: walkStart},
				otp.Leg{Mode: "WALK", Start: walkStart, End: end})
			bus.Transfers = 1
			return []otp.Itinerary{bus}, nil
		}
		return []otp.Itinerary{subway, itineraryBetween(start, end, otp.Leg{Mode: "WALK", Start: start, End: end})}, nil
	}}
	planner := &Planner{OTP: fake, Now: func() time.Time { return time.Date(2026, 10, 5, 7, 0, 0, 0, kst) }}
	planner.SetStations([]otp.Station{seoulStation})
	destination := Point{Latitude: 37.55407, Longitude: 126.97070, Name: "서울역"}
	itineraries, err := planner.Plan(context.Background(),
		PlanRequest{Origin: gangnam, Destination: destination, Arrive: &arrive})
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 3 ||
		itineraries[0].Legs[0].Mode != "WALK" || itineraries[0].End != "2026-10-05T09:00:00+09:00" ||
		itineraries[1].Legs[0].Mode != "SUBWAY" || itineraries[1].End != "2026-10-05T09:00:00+09:00" ||
		itineraries[2].Legs[0].Mode != "BUS" || itineraries[2].End != "2026-10-05T09:00:00+09:00" {
		t.Errorf("itineraries = %+v, want WALK, SUBWAY, BUS all ending 2026-10-05T09:00:00+09:00", itineraries)
	}
}

func TestViaBoth(t *testing.T) {
	// 구간 요청마다 요청 시각(없으면 14:00)부터 15분 걷는다.
	segmentWalk := func(request otp.Request) []otp.Itinerary {
		departure := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
		if request.Depart != nil {
			departure = *request.Depart
		}
		return []otp.Itinerary{itineraryBetween(departure.Format(time.RFC3339),
			departure.Add(15*time.Minute).Format(time.RFC3339), otp.Leg{Mode: "WALK", FromName: "x", ToName: "y"})}
	}

	t.Run("via_and_segmented_results_merged", func(t *testing.T) {
		checkViaBothViaAndSegmentedResultsMerged(t, segmentWalk)
	})
}

func checkViaBothViaAndSegmentedResultsMerged(t *testing.T, segmentWalk func(otp.Request) []otp.Itinerary) {
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if len(request.Via) == 0 {
			return segmentWalk(request), nil
		}
		if !request.Modes.TransitOnly || request.Modes.Transit.Modes[0].Mode != "SUBWAY" {
			return nil, otp.ErrNoRoute
		}
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:41:00+09:00",
			otp.Leg{Mode: "SUBWAY", Route: "2호선", FromName: "A", ToName: "B", TransitLeg: true})}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam, Via: []Point{yeouido}})
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 2 || itineraries[0].Legs[0].Mode != "WALK" || itineraries[0].DurationSeconds != 1800 ||
		itineraries[1].Legs[0].Route != "2호선" {
		t.Errorf("itineraries = %+v, want walk 1800s then subway 2호선", itineraries)
	}
}
