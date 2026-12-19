package route

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// fakeOTP 는 요청마다 answer 가 정한 itinerary 를 돌려준다. 탐색 변형·구간을 여러 goroutine 에서 부르므로 잠근다.
type fakeOTP struct {
	mutex  sync.Mutex
	answer func(otp.Request) ([]otp.Itinerary, error)
}

func (f *fakeOTP) Plan(_ context.Context, request otp.Request) ([]otp.Itinerary, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return f.answer(request)
}

var (
	seoul   = Point{Latitude: 37.5547, Longitude: 126.9707}
	yeouido = Point{Latitude: 37.5216, Longitude: 126.9243}
	gangnam = Point{Latitude: 37.4979, Longitude: 127.0276}
)

// itineraryBetween 은 start~end 여정이다. Duration 은 두 시각의 차다.
func itineraryBetween(start, end string, legs ...otp.Leg) otp.Itinerary {
	startTime, _ := time.Parse(time.RFC3339, start)
	endTime, _ := time.Parse(time.RFC3339, end)
	return otp.Itinerary{Start: start, End: end, DurationSeconds: endTime.Sub(startTime).Seconds(), Legs: legs}
}

// walkingOTP 는 모든 요청에 14:00~14:30 도보 여정 하나를 돌려준다.
func walkingOTP() *fakeOTP {
	return &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			otp.Leg{Mode: "WALK"})}, nil
	}}
}

func TestPlanSingle(t *testing.T) {
	t.Run("depart_variant_results_merged", checkPlanSingleDepartVariantsMerged)

	t.Run("arrive_by_anchored_destination_candidates_reach_exit_on_time", checkPlanSingleArriveByAnchoredDestination)
}

func checkPlanSingleDepartVariantsMerged(t *testing.T) {
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		switch {
		case !request.Modes.TransitOnly:
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
				otp.Leg{Mode: "BUS", Route: "402", TransitLeg: true})}, nil
		case request.Modes.Transit.Modes[0].Mode == "SUBWAY":
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:35:00+09:00",
				otp.Leg{Mode: "SUBWAY", Route: "서울4호선", TransitLeg: true})}, nil
		default:
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:40:00+09:00",
				otp.Leg{Mode: "BUS", Route: "401", TransitLeg: true})}, nil
		}
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 3 || itineraries[0].Legs[0].Route != "402" ||
		itineraries[1].Legs[0].Route != "서울4호선" || itineraries[2].Legs[0].Route != "401" {
		t.Errorf("itineraries = %+v, want routes 402, 서울4호선, 401", itineraries)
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

	t.Run("via_no_route_keeps_segmented_results", func(t *testing.T) {
		checkViaBothViaNoRouteKeepsSegmentedResults(t, segmentWalk)
	})
}

func checkViaBothViaAndSegmentedResultsMerged(t *testing.T, segmentWalk func(otp.Request) []otp.Itinerary) {
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if len(request.Via) > 0 {
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:41:00+09:00",
				otp.Leg{Mode: "BUS", Route: "152", FromName: "A", ToName: "B"})}, nil
		}
		return segmentWalk(request), nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam, Via: []Point{yeouido}})
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 2 || itineraries[0].Legs[0].Mode != "WALK" || itineraries[0].DurationSeconds != 1800 ||
		itineraries[1].Legs[0].Route != "152" {
		t.Errorf("itineraries = %+v, want walk 1800s then bus 152", itineraries)
	}
}

func checkViaBothViaNoRouteKeepsSegmentedResults(t *testing.T, segmentWalk func(otp.Request) []otp.Itinerary) {
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if len(request.Via) > 0 {
			return nil, otp.ErrNoRoute
		}
		return segmentWalk(request), nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam, Via: []Point{yeouido}})
	if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Mode != "WALK" {
		t.Errorf("itineraries = %+v, err = %v, want one walk itinerary", itineraries, err)
	}
}

func planVia(t *testing.T, via Point) []otp.Itinerary {
	t.Helper()
	planner := &Planner{OTP: busEachSegment()}
	planner.SetStations([]otp.Station{seoulStation})
	itineraries, err := planner.Plan(context.Background(),
		PlanRequest{Origin: yeouido, Destination: gangnam, Via: []Point{via}})
	if err != nil {
		t.Fatal(err)
	}
	return itineraries
}

// 구간마다 10분. 대중교통 고정 구간은 도보·버스·도보다.
func newBoundaryOTP() *fakeOTP {
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		departure := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
		if request.Depart != nil {
			departure = *request.Depart
		}
		legs := []otp.Leg{{Mode: "WALK"}}
		if request.Modes.TransitOnly {
			legs = []otp.Leg{{Mode: "WALK"}, {Mode: "BUS", Route: "1", TransitLeg: true}, {Mode: "WALK"}}
		}
		return []otp.Itinerary{itineraryBetween(departure.Format(time.RFC3339),
			departure.Add(10*time.Minute).Format(time.RFC3339), legs...)}, nil
	}}
}

func TestExtend(t *testing.T) {
	stayVia := Point{Latitude: seoul.Latitude, Longitude: seoul.Longitude, StayMinutes: 30}
	anchoredVia := Point{Latitude: 37.55407, Longitude: 126.97070, Name: "서울역"}
	anchoredStayVia := Point{Latitude: 37.55407, Longitude: 126.97070, Name: "서울역", StayMinutes: 30}

	t.Run("next_segment_departs_at_previous_arrival", checkExtendNextSegmentDepartsAtPreviousArrival)

	boundaryOTP := newBoundaryOTP()

	t.Run("walk_walk_boundary_not_transfer", func(t *testing.T) { checkExtendWalkWalkBoundaryNotTransfer(t, boundaryOTP) })

	t.Run("transit_transit_boundary_counts_transfer", func(t *testing.T) {
		checkExtendTransitTransitBoundaryCountsTransfer(t, boundaryOTP)
	})

	t.Run("stay_via_next_segment_departs_after_stay", func(t *testing.T) {
		checkExtendStayViaNextSegmentDepartsAfterStay(t, stayVia)
	})

	t.Run("stay_via_boundary_not_transfer", func(t *testing.T) { checkExtendStayViaBoundaryNotTransfer(t, stayVia) })

	t.Run("stay_via_marks_arriving_leg", func(t *testing.T) { checkExtendStayViaMarksArrivingLeg(t, stayVia) })

	t.Run("anchored_via_next_segment_departs_after_transfer_slack", func(t *testing.T) {
		checkExtendAnchoredViaNextSegmentDepartsAfterTransferSlack(t, anchoredVia)
	})

	t.Run("anchored_via_marks_transfer_slack", func(t *testing.T) {
		checkExtendAnchoredViaMarksTransferSlack(t, anchoredVia)
	})

	t.Run("anchored_stay_via_no_transfer_slack", func(t *testing.T) {
		checkExtendAnchoredStayViaNoTransferSlack(t, anchoredStayVia)
	})
}

func checkExtendNextSegmentDepartsAtPreviousArrival(t *testing.T) {
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.Depart == nil { // 1구간: 14:30·14:25 도착 후보 둘
			return []otp.Itinerary{
				itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
					otp.Leg{Mode: "WALK", ToName: "여의도"}),
				itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:25:00+09:00",
					otp.Leg{Mode: "WALK", ToName: "여의도B"}),
			}, nil
		}
		return []otp.Itinerary{itineraryBetween(request.Depart.Format(time.RFC3339),
			request.Depart.Add(20*time.Minute).Format(time.RFC3339),
			otp.Leg{Mode: "BICYCLE", RentedBike: true, FromName: "여의도", ToName: "강남"})}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), PlanRequest{Origin: seoul,
		Destination: gangnam, Via: []Point{yeouido}, Modes: []SegmentMode{ModeWalk, ModeBike}})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].End != "2026-09-14T14:45:00+09:00" || itineraries[0].DurationSeconds != 2700 {
		t.Errorf("End, Duration = %s, %v, want 2026-09-14T14:45:00+09:00, 2700",
			itineraries[0].End, itineraries[0].DurationSeconds)
	}
}

func checkExtendWalkWalkBoundaryNotTransfer(t *testing.T, boundaryOTP *fakeOTP) {
	itineraries, err := (&Planner{OTP: boundaryOTP}).Plan(context.Background(), PlanRequest{Origin: seoul,
		Destination: gangnam, Via: []Point{yeouido}, Modes: []SegmentMode{ModeWalk, ModeWalk}})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Transfers != 0 {
		t.Errorf("Transfers = %d, want 0", itineraries[0].Transfers)
	}
}

func checkExtendTransitTransitBoundaryCountsTransfer(t *testing.T, boundaryOTP *fakeOTP) {
	itineraries, err := (&Planner{OTP: boundaryOTP}).Plan(context.Background(), PlanRequest{Origin: seoul,
		Destination: gangnam, Via: []Point{yeouido}, Modes: []SegmentMode{ModeTransit, ModeTransit}})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Transfers != 1 {
		t.Errorf("Transfers = %d, want 1", itineraries[0].Transfers)
	}
}

func checkExtendStayViaNextSegmentDepartsAfterStay(t *testing.T, stayVia Point) {
	// 14:20 도착 + 체류 30분 = 14:50 출발, 20분 버스로 15:10 도착
	got := planVia(t, stayVia)[0]
	if got.End != "2026-09-14T15:10:00+09:00" || got.DurationSeconds != 4200 {
		t.Errorf("End, Duration = %s, %v, want 2026-09-14T15:10:00+09:00, 4200", got.End, got.DurationSeconds)
	}
}

func checkExtendStayViaBoundaryNotTransfer(t *testing.T, stayVia Point) {
	if got := planVia(t, stayVia)[0].Transfers; got != 0 {
		t.Errorf("Transfers = %d, want 0", got)
	}
}

func checkExtendStayViaMarksArrivingLeg(t *testing.T, stayVia Point) {
	legs := planVia(t, stayVia)[0].Legs
	if legs[0].StayVia != 1 || legs[0].StaySeconds != 1800 || legs[1].StayVia != 0 || legs[1].StaySeconds != 0 {
		t.Errorf("StayVia, StaySeconds = (%d, %v), (%d, %v), want (1, 1800), (0, 0)",
			legs[0].StayVia, legs[0].StaySeconds, legs[1].StayVia, legs[1].StaySeconds)
	}
}

func checkExtendAnchoredViaNextSegmentDepartsAfterTransferSlack(t *testing.T, anchoredVia Point) {
	// 0번은 경유 탐색 결과(30분), 1번이 구간별 결합: 14:20 도착 + 환승 여유 120초 = 14:22 출발, 14:42 도착
	if got := planVia(t, anchoredVia)[1].End; got != "2026-09-14T14:42:00+09:00" {
		t.Errorf("End = %s, want 2026-09-14T14:42:00+09:00", got)
	}
}

func checkExtendAnchoredViaMarksTransferSlack(t *testing.T, anchoredVia Point) {
	legs := planVia(t, anchoredVia)[1].Legs
	if legs[0].ViaTransferSeconds != 120 || legs[1].ViaTransferSeconds != 0 {
		t.Errorf("ViaTransferSeconds = %v, %v, want 120, 0", legs[0].ViaTransferSeconds, legs[1].ViaTransferSeconds)
	}
}

func checkExtendAnchoredStayViaNoTransferSlack(t *testing.T, anchoredStayVia Point) {
	got := planVia(t, anchoredStayVia)[0]
	if got.Legs[0].ViaTransferSeconds != 0 || got.End != "2026-09-14T15:10:00+09:00" {
		t.Errorf("ViaTransferSeconds, End = %v, %s, want 0, 2026-09-14T15:10:00+09:00",
			got.Legs[0].ViaTransferSeconds, got.End)
	}
}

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

// 학습값은 이동 중 평균이고 OTP 의 속도는 평지 최대속도라, OTP 에 넣는 값은 학습값보다 크다. 방향이 뒤집혀도 ETA 가
// 그럴듯하게 틀릴 뿐 오류는 나지 않는다.
func TestOTPSpeed(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		convert func(float64) float64
		average float64
		want    float64
	}{
		{"walk_average_scaled_up_to_otp_speed", WalkOTPSpeed, 1.2, 1.2333},
		{"bike_average_scaled_up_to_otp_speed", BikeOTPSpeed, 3.5, 3.9326},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := testCase.convert(testCase.average); math.Abs(got-testCase.want) > 0.0001 {
				t.Errorf("convert(%v) = %v, want %v", testCase.average, got, testCase.want)
			}
		})
	}
}
