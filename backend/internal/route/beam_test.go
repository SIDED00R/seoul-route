package route

import (
	"context"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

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
			withTransfers("r1", "2026-09-14T14:30:00+09:00", 2),
			withTransfers("r2", "2026-09-14T14:31:00+09:00", 2),
			withTransfers("r3", "2026-09-14T14:32:00+09:00", 2),
			withTransfers("r4", "2026-09-14T14:33:00+09:00", 2),
			withTransfers("r5", "2026-09-14T14:45:00+09:00", 0),
		}, nil
	}}
	itineraries, err := (&Planner{OTP: fake}).Plan(context.Background(), walkLocked)
	if err != nil {
		t.Fatal(err)
	}
	// 빔 폭 3: 최단 r1, 환승이 적은 r5, 남은 자리에 다음으로 빠른 r2. 결과는 점수순이다.
	if len(itineraries) != 3 || itineraries[0].Legs[0].Route != "r1" || itineraries[1].Legs[0].Route != "r2" ||
		itineraries[2].Legs[0].Route != "r5" {
		t.Errorf("itineraries = %+v, want routes r1, r2, r5", itineraries)
	}
}
