package route

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

func TestPlanSingle(t *testing.T) {
	t.Run("each_label_found_by_its_own_search", checkPlanSingleEachLabelFoundByItsOwnSearch)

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
	near := Point{Latitude: seoul.Latitude + 0.02, Longitude: seoul.Longitude} // 약 2.2km
	itineraries, err := (&Planner{OTP: &fakeOTP{answer: answerByVariant}}).Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: near})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, itinerary := range itineraries {
		for _, label := range itinerary.Labels {
			got[label] = itinerary.DurationSeconds / 60
		}
	}
	want := map[string]float64{labelFastest: 30, labelLeastWalking: 36, labelFewestTransfers: 38, labelSubwayOnly: 38,
		labelBusOnly: 44, labelBikeOnly: 45, labelWalkOnly: 50}
	if !maps.Equal(got, want) {
		t.Errorf("label minutes = %v, want %v", got, want)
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
		switch {
		case request.Modes.Only || request.WalkReluctance > 0:
			return nil, otp.ErrNoRoute
		case request.Modes.TransitOnly && request.Modes.Transit.Modes[0].Mode == "SUBWAY":
			return []otp.Itinerary{subway}, nil
		case request.Modes.TransitOnly:
			return []otp.Itinerary{itineraryBetween(start, end,
				otp.Leg{Mode: "BUS", Route: "401", TransitLeg: true, Start: start, End: walkStart},
				otp.Leg{Mode: "WALK", Start: walkStart, End: end})}, nil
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
		itineraries[1].Legs[0].Mode != "BUS" || itineraries[1].End != "2026-10-05T09:00:00+09:00" ||
		itineraries[2].Legs[0].Mode != "SUBWAY" || itineraries[2].End != "2026-10-05T09:00:00+09:00" {
		t.Errorf("itineraries = %+v, want WALK, BUS, SUBWAY all ending 2026-10-05T09:00:00+09:00", itineraries)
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
			otp.Leg{Mode: "SUBWAY", Route: "2호선", FromName: "A", ToName: "B"})}, nil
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
