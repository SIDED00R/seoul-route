package realtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 서울역 4호선 회현방면 열차 하나가 eta 초 뒤에 온다.
func line4Arrival(t *testing.T, eta int) *Corrector {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"errorMessage":{"status":200,"code":"INFO-000","message":"ok"},"realtimeArrivalList":[
		 {"subwayId":"1004","trainLineNm":"불암산행 - 회현방면","barvlDt":"%d","arvlCd":"99"}]}`, eta)
	}))
	t.Cleanup(upstream.Close)
	return &Corrector{Subway: &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now }}
}

// 서울역에서 회현방면으로 타는 4호선 leg. 실시간 도착은 line4Arrival 이 준다.
func line4Leg(start, end int) otp.Leg {
	return otp.Leg{Mode: "SUBWAY", Route: "서울4호선", RouteID: "seoul:RR_4", FromName: "서울(4호선)",
		NextStop: "회현(4호선)", TransitLeg: true, Start: at(start), End: at(end), NextDepartures: []string{at(900)}}
}

// 실시간 정보가 없는 환승 뒤 지하철 leg. next 는 시간표상 다음 출발들.
func laterSubwayLeg(start, end int, next ...int) otp.Leg {
	leg := otp.Leg{Mode: "SUBWAY", Route: "서울3호선", RouteID: "seoul:RR_3", FromName: "충무로(3호선)", TransitLeg: true,
		Start: at(start), End: at(end)}
	for _, seconds := range next {
		leg.NextDepartures = append(leg.NextDepartures, at(seconds))
	}
	return leg
}

func walkLeg(start, end int) otp.Leg {
	return otp.Leg{Mode: "WALK", DurationSeconds: float64(end - start), Start: at(start), End: at(end)}
}

// 도보(540~600) → 4호선(600~1200) → 환승 도보(1200~1320) → 3호선(1500~2100, 여유 180초) → 도보(2100~2160).
func subwayTransferItinerary() otp.Itinerary {
	legs := []otp.Leg{
		walkLeg(540, 600), line4Leg(600, 1200), walkLeg(1200, 1320), laterSubwayLeg(1500, 2100, 1800, 2100),
		walkLeg(2100, 2160),
	}
	return otp.Itinerary{Start: at(540), End: at(2160), DurationSeconds: 1620, Transfers: 1, Legs: legs}
}

// 도보(300) → 402 → 도보 → 버스 → 도보 → 버스 → 도보(환승 2회). b = 시간표 첫 탑승(초, now 기준).
func busTransferItinerary(boardSeconds int) otp.Itinerary {
	legs := []otp.Leg{
		{Mode: "WALK", DurationSeconds: 300, Start: at(boardSeconds - 300), End: at(boardSeconds)},
		{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1", TransitLeg: true,
			Start: at(boardSeconds), End: at(boardSeconds + 1200)},
		{Mode: "WALK", DurationSeconds: 120, Start: at(boardSeconds + 1200), End: at(boardSeconds + 1320)},
		{Mode: "BUS", Route: "B2", RouteID: "seoul:B_2", FromStopID: "seoul:BS_20", TransitLeg: true,
			Start: at(boardSeconds + 1440), End: at(boardSeconds + 2640)},
		{Mode: "WALK", DurationSeconds: 60, Start: at(boardSeconds + 2640), End: at(boardSeconds + 2700)},
		{Mode: "BUS", Route: "B3", RouteID: "seoul:B_3", FromStopID: "seoul:BS_30", TransitLeg: true,
			Start: at(boardSeconds + 2820), End: at(boardSeconds + 4020)},
		{Mode: "WALK", DurationSeconds: 300, Start: at(boardSeconds + 4020), End: at(boardSeconds + 4320)},
	}
	return otp.Itinerary{
		Start:           at(boardSeconds - 300),
		End:             at(boardSeconds + 4320),
		DurationSeconds: 4620,
		Transfers:       2,
		Legs:            legs,
	}
}

func busCorrector(t *testing.T) *Corrector {
	var calls int32
	upstream := fakeBus(t, &calls)
	t.Cleanup(upstream.Close)
	return &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
}

func adjustSingle(corrector *Corrector, in otp.Itinerary) otp.Itinerary {
	return corrector.Adjust(context.Background(), []otp.Itinerary{in})[0]
}

func TestCorrectorAdjustTransfers(t *testing.T) {
	t.Run("subway_delay_equal_to_slack_keeps_connection", checkAdjustTransfersSubwayDelayEqualToSlackKeepsConnection)
	t.Run("subway_delay_beyond_slack_takes_next_train", checkAdjustTransfersSubwayDelayBeyondSlackTakesNextTrain)
	t.Run("crossing_wait_on_transfer_walk_beyond_slack_takes_next_train",
		checkAdjustTransfersCrossingWaitOnTransferWalkBeyondSlackTakesNextTrain)
	t.Run("crossing_wait_before_replan_splice_not_added_again",
		checkAdjustTransfersCrossingWaitBeforeReplanSpliceNotAddedAgain)
	t.Run("platform_transfer_within_slack_keeps_train", checkAdjustTransfersPlatformTransferWithinSlackKeepsTrain)
	t.Run("platform_transfer_beyond_slack_takes_next_train",
		checkAdjustTransfersPlatformTransferBeyondSlackTakesNextTrain)
	t.Run("no_next_departure_shifts_by_delay", checkAdjustTransfersNoNextDepartureShiftsByDelay)
	t.Run("bus_to_subway_transfer_beyond_slack_shifts_by_delay",
		checkAdjustTransfersBusToSubwayTransferBeyondSlackShiftsByDelay)
	t.Run("second_transfer_within_slack_keeps_arrival", checkAdjustTransfersSecondTransferWithinSlackKeepsArrival)
	t.Run("earlier_first_bus_keeps_later_transfers", checkAdjustTransfersEarlierFirstBusKeepsLaterTransfers)
	t.Run("later_first_bus_shifts_tail", checkAdjustTransfersLaterFirstBusShiftsTail)
	t.Run("stay_via_delay_beyond_gap_takes_next_train", checkAdjustTransfersStayViaDelayBeyondGapTakesNextTrain)
	t.Run("stay_via_delay_within_gap_keeps_train", checkAdjustTransfersStayViaDelayWithinGapKeepsTrain)
	t.Run("stay_via_followed_by_walk_counts_stay_once", checkAdjustTransfersStayViaFollowedByWalkCountsStayOnce)
	t.Run("via_transfer_slack_after_walk_takes_next_train",
		checkAdjustTransfersViaTransferSlackAfterWalkTakesNextTrain)
	t.Run("via_transfer_slack_in_access_skips_earlier_train",
		checkAdjustTransfersViaTransferSlackInAccessSkipsEarlierTrain)
}

// 첫 열차 +180초 = 환승 여유(180초) 경계 → 둘째 열차·도착은 시간표 그대로, 출발만 +180.
func checkAdjustTransfersSubwayDelayEqualToSlackKeepsConnection(t *testing.T) {
	in := subwayTransferItinerary()
	got := adjustSingle(line4Arrival(t, 780), in)
	if !got.Realtime || got.RealtimeDeltaSeconds != 0 || got.End != in.End || got.Legs[3].Start != in.Legs[3].Start ||
		got.Legs[1].Start != at(780) || got.Legs[2].End != at(1500) || got.Start != at(720) || got.DurationSeconds != 1440 {
		t.Fatalf("delta=%v end=%s second=%s start=%s dur=%v", got.RealtimeDeltaSeconds, got.End, got.Legs[3].Start,
			got.Start, got.DurationSeconds)
	}
}

// 첫 열차 +190초 > 여유 180초 → 도보 끝 1510 이후 첫 3호선 1800 → 도착 +300(지연 190초보다 더 늦다).
func checkAdjustTransfersSubwayDelayBeyondSlackTakesNextTrain(t *testing.T) {
	got := adjustSingle(line4Arrival(t, 790), subwayTransferItinerary())
	if got.RealtimeDeltaSeconds != 300 || got.Legs[3].Start != at(1800) || got.End != at(2460) ||
		got.Legs[2].End != at(1510) || got.Start != at(730) || got.DurationSeconds != 1730 {
		t.Fatalf("delta=%v second=%s end=%s dur=%v",
			got.RealtimeDeltaSeconds, got.Legs[3].Start, got.End, got.DurationSeconds)
	}
}

// 환승 도보의 신호 횡단보도 대기도 여유를 먹는다. +110 에 대기 76 이면 1506 > 1500.
func checkAdjustTransfersCrossingWaitOnTransferWalkBeyondSlackTakesNextTrain(t *testing.T) {
	in := subwayTransferItinerary()
	in.Legs[2].CrossingWaitSeconds = 76
	got := adjustSingle(line4Arrival(t, 710), in)
	if got.RealtimeDeltaSeconds != 300 || got.Legs[3].Start != at(1800) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[3].Start)
	}
}

// 재탐색이 이어 붙인 자리(앞 도보 끝 1320 과 뒤 도보 시작 1380 사이) 앞의 대기는 이미 뒤 구간 시각에
// 들어 있으므로 다시 더하지 않는다. 지연 60초면 1430+60 = 1490 ≤ 1500 이라 그대로다.
func checkAdjustTransfersCrossingWaitBeforeReplanSpliceNotAddedAgain(t *testing.T) {
	before := walkLeg(1200, 1320)
	before.CrossingWaitSeconds = 114
	in := otp.Itinerary{Start: at(540), End: at(2160), DurationSeconds: 1620, Transfers: 1, Replanned: true,
		Legs: []otp.Leg{walkLeg(540, 600), line4Leg(600, 1200), before, walkLeg(1380, 1430),
			laterSubwayLeg(1500, 2100, 1800), walkLeg(2100, 2160)}}
	got := adjustSingle(line4Arrival(t, 660), in)
	if got.RealtimeDeltaSeconds != 0 || got.Legs[4].Start != at(1500) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[4].Start)
	}
}

// 도보 leg 없는 환승은 TransferSlackSeconds(120초)를 더한다. 여유 200초: +60 → 1380 ≤ 1400 그대로.
func checkAdjustTransfersPlatformTransferWithinSlackKeepsTrain(t *testing.T) {
	in := otp.Itinerary{Start: at(540), End: at(2060), DurationSeconds: 1520, Transfers: 1, Legs: []otp.Leg{
		walkLeg(540, 600), line4Leg(600, 1200), laterSubwayLeg(1400, 2000, 1700), walkLeg(2000, 2060)}}
	got := adjustSingle(line4Arrival(t, 660), in)
	if got.RealtimeDeltaSeconds != 0 || got.Legs[2].Start != at(1400) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[2].Start)
	}
}

// +100 → 1200 + 100 + 120 = 1420 > 1400 이라 다음 열차 1700.
func checkAdjustTransfersPlatformTransferBeyondSlackTakesNextTrain(t *testing.T) {
	in := otp.Itinerary{Start: at(540), End: at(2060), DurationSeconds: 1520, Transfers: 1, Legs: []otp.Leg{
		walkLeg(540, 600), line4Leg(600, 1200), laterSubwayLeg(1400, 2000, 1700), walkLeg(2000, 2060)}}
	got := adjustSingle(line4Arrival(t, 700), in)
	if got.RealtimeDeltaSeconds != 300 || got.Legs[2].Start != at(1700) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[2].Start)
	}
}

func checkAdjustTransfersNoNextDepartureShiftsByDelay(t *testing.T) {
	in := subwayTransferItinerary()
	in.Legs[3].NextDepartures = nil
	got := adjustSingle(line4Arrival(t, 790), in)
	if got.RealtimeDeltaSeconds != 190 || got.Legs[3].Start != at(1690) || got.End != at(2350) {
		t.Fatalf("delta=%v second=%s end=%s", got.RealtimeDeltaSeconds, got.Legs[3].Start, got.End)
	}
}

// 버스 → 지하철 환승은 여유(0초)를 넘겨도 지연(+60)만큼만 민다.
func checkAdjustTransfersBusToSubwayTransferBeyondSlackShiftsByDelay(t *testing.T) {
	in := otp.Itinerary{Start: at(300), End: at(2700), DurationSeconds: 2400, Transfers: 1, Legs: []otp.Leg{
		{Mode: "WALK", DurationSeconds: 300, Start: at(300), End: at(600)},
		{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1", TransitLeg: true,
			Start: at(600), End: at(1800)},
		walkLeg(1800, 1920), laterSubwayLeg(2040, 2640, 2340), walkLeg(2640, 2700),
	}}
	got := adjustSingle(busCorrector(t), in)
	if got.RealtimeDeltaSeconds != 60 || got.Legs[3].Start != at(2100) || got.End != at(2760) {
		t.Fatalf("delta=%v second=%s end=%s", got.RealtimeDeltaSeconds, got.Legs[3].Start, got.End)
	}
}

// 첫 환승을 놓쳐 둘째 열차가 +300 이 돼도, 둘째 환승 여유(480초) 안이면 셋째 열차·도착은 그대로.
func checkAdjustTransfersSecondTransferWithinSlackKeepsArrival(t *testing.T) {
	third := laterSubwayLeg(2640, 3240, 2940)
	third.Route, third.RouteID = "서울5호선", "seoul:RR_5"
	in := otp.Itinerary{Start: at(540), End: at(3300), DurationSeconds: 2760, Transfers: 2, Legs: []otp.Leg{
		walkLeg(540, 600), line4Leg(600, 1200), walkLeg(1200, 1320), laterSubwayLeg(1500, 2100, 1800, 2100),
		walkLeg(2100, 2160), third, walkLeg(3240, 3300)}}
	got := adjustSingle(line4Arrival(t, 790), in)
	if got.RealtimeDeltaSeconds != 0 || got.End != at(3300) || got.Legs[3].Start != at(1800) ||
		got.Legs[4].End != at(2460) || got.Legs[5].Start != at(2640) {
		t.Fatalf("delta=%v end=%s second=%s third=%s", got.RealtimeDeltaSeconds, got.End, got.Legs[3].Start,
			got.Legs[5].Start)
	}
}

// 첫 차가 시간표보다 이르면(접근 300초 → 120초 차는 놓치고 660초 차, 시간표 1710초 → −1050)
// 첫 탑승과 그 뒤 환승 도보까지만 당기고, 둘째 탑승부터 도착은 시간표 그대로 둔다.
func checkAdjustTransfersEarlierFirstBusKeepsLaterTransfers(t *testing.T) {
	in := busTransferItinerary(1710)
	got := adjustSingle(busCorrector(t), in)
	if !got.Realtime || got.RealtimeDeltaSeconds != 0 || got.End != in.End || got.Legs[3].Start != in.Legs[3].Start ||
		got.Legs[5].Start != in.Legs[5].Start || got.Legs[1].Start != at(660) || got.Legs[2].End != at(1980) ||
		got.Start != at(360) || got.DurationSeconds != 5670 {
		t.Fatalf("delta=%v end=%s second=%s board=%s walkEnd=%s start=%s dur=%v", got.RealtimeDeltaSeconds, got.End,
			got.Legs[3].Start, got.Legs[1].Start, got.Legs[2].End, got.Start, got.DurationSeconds)
	}
}

// 첫 차가 시간표보다 늦으면(+60) 뒤 구간과 도착도 같이 민다.
func checkAdjustTransfersLaterFirstBusShiftsTail(t *testing.T) {
	got := adjustSingle(busCorrector(t), busTransferItinerary(600))
	if got.RealtimeDeltaSeconds != 60 || got.End != at(4980) || got.Legs[3].Start != at(2100) ||
		got.Start != at(360) || got.DurationSeconds != 4620 {
		t.Fatalf("delta=%v end=%s second=%s start=%s dur=%v", got.RealtimeDeltaSeconds, got.End, got.Legs[3].Start,
			got.Start, got.DurationSeconds)
	}
}

// 체류 경유지(1800초)에 닿는 열차가 190초 늦으면 1200 + 190 + 1800 = 3190 > 3060 이라 다음 열차(3420).
func checkAdjustTransfersStayViaDelayBeyondGapTakesNextTrain(t *testing.T) {
	stay := line4Leg(600, 1200)
	stay.StayVia, stay.StaySeconds = 1, 1800
	in := otp.Itinerary{Start: at(540), End: at(3660), DurationSeconds: 3120, Transfers: 1, Legs: []otp.Leg{
		walkLeg(540, 600), stay, laterSubwayLeg(3060, 3600, 3420, 3780), walkLeg(3600, 3660)}}
	got := adjustSingle(line4Arrival(t, 790), in)
	if got.RealtimeDeltaSeconds != 360 || got.Legs[2].Start != at(3420) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[2].Start)
	}
}

// 체류가 끝난 뒤에도 원래 열차를 탈 수 있으면 그대로다(1200 + 50 + 1800 = 3050 ≤ 3060).
func checkAdjustTransfersStayViaDelayWithinGapKeepsTrain(t *testing.T) {
	stay := line4Leg(600, 1200)
	stay.StayVia, stay.StaySeconds = 1, 1800
	in := otp.Itinerary{Start: at(540), End: at(3660), DurationSeconds: 3120, Transfers: 1, Legs: []otp.Leg{
		walkLeg(540, 600), stay, laterSubwayLeg(3060, 3600, 3420, 3780), walkLeg(3600, 3660)}}
	got := adjustSingle(line4Arrival(t, 650), in)
	if got.RealtimeDeltaSeconds != 0 || got.Legs[2].Start != at(3060) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[2].Start)
	}
}

// 체류 경유지 뒤에 도보가 끼면 도보 끝 시각에 체류가 이미 들어 있다. 3050 + 190 = 3240 → 3420 열차.
func checkAdjustTransfersStayViaFollowedByWalkCountsStayOnce(t *testing.T) {
	stay := line4Leg(600, 1200)
	stay.StayVia, stay.StaySeconds = 1, 1800
	in := otp.Itinerary{Start: at(540), End: at(3660), DurationSeconds: 3120, Transfers: 1, Legs: []otp.Leg{
		walkLeg(540, 600), stay, walkLeg(3000, 3050), laterSubwayLeg(3060, 3600, 3420, 3780),
		walkLeg(3600, 3660)}}
	got := adjustSingle(line4Arrival(t, 790), in)
	if got.RealtimeDeltaSeconds != 360 || got.Legs[3].Start != at(3420) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[3].Start)
	}
}

// 도보 leg 가 앵커링된 경유지(체류 0)에 닿으면 환승 여유 120초가 지나야 탄다.
// 1300 + 100 + 120 = 1520 > 1430 → 1730 열차(+300). 여유가 없으면 1400 ≤ 1430 이라 그대로였다.
func checkAdjustTransfersViaTransferSlackAfterWalkTakesNextTrain(t *testing.T) {
	via := walkLeg(1200, 1300)
	via.ViaTransferSeconds = 120
	in := otp.Itinerary{Start: at(540), End: at(2060), DurationSeconds: 1520, Transfers: 1, Legs: []otp.Leg{
		walkLeg(540, 600), line4Leg(600, 1200), via, laterSubwayLeg(1430, 2000, 1730, 2030),
		walkLeg(2000, 2060)}}
	got := adjustSingle(line4Arrival(t, 700), in)
	if got.RealtimeDeltaSeconds != 300 || got.Legs[3].Start != at(1730) {
		t.Fatalf("delta=%v second=%s", got.RealtimeDeltaSeconds, got.Legs[3].Start)
	}
}

// 첫 탑승 앞 도보가 앵커링된 경유지에 닿으면 접근시간에 환승 여유 120초를 더해, 그 안(660초)에 오는 차는 못 탄다.
func checkAdjustTransfersViaTransferSlackInAccessSkipsEarlierTrain(t *testing.T) {
	access := walkLeg(0, 600)
	access.ViaTransferSeconds = 120
	in := otp.Itinerary{Start: at(0), End: at(1300), DurationSeconds: 1300, Legs: []otp.Leg{access, line4Leg(720, 1300)}}
	got := adjustSingle(line4Arrival(t, 660), in)
	if got.Legs[1].Start != at(720) || got.RealtimeDeltaSeconds < 0 {
		t.Fatalf("start=%s delta=%v", got.Legs[1].Start, got.RealtimeDeltaSeconds)
	}
}
