package route

import (
	"context"
	"slices"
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

func TestPrune(t *testing.T) {
	// 구간 수단을 고정한 단일 구간 요청은 구간별 탐색(빔)을 거친다.
	walkLocked := PlanRequest{Origin: seoul, Destination: gangnam, Modes: []SegmentMode{ModeWalk}}

	t.Run("same_signature_keeps_earliest_end", func(t *testing.T) {
		checkPruneSameSignatureKeepsEarliestEnd(t, walkLocked)
	})

	t.Run("later_candidate_with_fewer_transfers_kept_in_beam", func(t *testing.T) {
		checkPruneLaterCandidateWithFewerTransfersKept(t, walkLocked)
	})
}

func checkPruneSameSignatureKeepsEarliestEnd(t *testing.T, walkLocked PlanRequest) {
	// 늦게 출발해 먼저 도착하는 402 를 남겨야 한다. 마지막 중복 정리는 먼저 출발하는 쪽을 남기므로 결과가 갈린다.
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{
			itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:40:00+09:00",
				otp.Leg{Mode: "BUS", Route: "402", FromName: "A", ToName: "B"}),
			itineraryBetween("2026-09-14T14:01:00+09:00", "2026-09-14T14:35:00+09:00",
				otp.Leg{Mode: "BUS", Route: "402", FromName: "A", ToName: "B"}),
			itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:50:00+09:00",
				otp.Leg{Mode: "BUS", Route: "150", FromName: "A", ToName: "B"}),
		}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), walkLocked)
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 2 || itineraries[0].Start != "2026-09-14T14:01:00+09:00" ||
		itineraries[0].End != "2026-09-14T14:35:00+09:00" || itineraries[1].Legs[0].Route != "150" {
		t.Errorf("itineraries = %+v, want 402 14:01~14:35 then 150", itineraries)
	}
}

func checkPruneLaterCandidateWithFewerTransfersKept(t *testing.T, walkLocked PlanRequest) {
	withTransfers := func(route, end string, transfers int) otp.Itinerary {
		itinerary := itineraryBetween("2026-09-14T14:00:00+09:00", end,
			otp.Leg{Mode: "BUS", Route: route, FromName: "A", ToName: "B"})
		itinerary.Transfers, itinerary.WalkDistanceMeters = transfers, 500
		return itinerary
	}
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{
			withTransfers("r0", "2026-09-14T14:30:00+09:00", 2),
			withTransfers("r1", "2026-09-14T14:31:00+09:00", 2),
			withTransfers("r2", "2026-09-14T14:32:00+09:00", 2),
			withTransfers("r3", "2026-09-14T14:33:00+09:00", 2),
			withTransfers("r4", "2026-09-14T14:34:00+09:00", 2),
			withTransfers("r5", "2026-09-14T14:35:00+09:00", 2),
			withTransfers("r6", "2026-09-14T14:36:00+09:00", 2),
			withTransfers("r7", "2026-09-14T14:37:00+09:00", 2),
			withTransfers("r8", "2026-09-14T14:38:00+09:00", 2),
			withTransfers("few", "2026-09-14T14:55:00+09:00", 0),
		}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), walkLocked)
	if err != nil {
		t.Fatal(err)
	}
	// 가장 늦게 도착해도 환승이 적은 few 가 한 자리를 차지하고, 남은 자리는 빠른 순서로 채워 r7 과 r8 이 빠진다.
	var routes []string
	for _, itinerary := range itineraries {
		routes = append(routes, itinerary.Legs[0].Route)
	}
	want := []string{"r0", "r1", "r2", "r3", "r4", "r5", "r6", "few"}
	if !slices.Equal(routes, want) {
		t.Errorf("routes = %v, want %v", routes, want)
	}
}
