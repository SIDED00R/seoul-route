package route

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
)

// bus402InTenMinutes 는 정류장 1 에 402번이 10분 뒤 온다는 버스 도착정보 응답이다.
const bus402InTenMinutes = `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
 {"stId":"1","arrmsg1":"10분후[5번째 전]","exps1":"600","arrmsg2":"","exps2":""}]}}`

// busCorrector 는 서울 버스 도착정보 API 대신 body 를 돌려주는 서버에 붙은 실시간 보정기다.
func busCorrector(t *testing.T, now time.Time, body string) *realtime.Corrector {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return &realtime.Corrector{Bus: &realtime.BusClient{Key: "k", HTTP: server.Client(), Base: server.URL},
		Now: func() time.Time { return now }}
}

// bus402AndSubway 는 14:00 에 정류장 1 에서 타고 busTransfers 번 갈아타는 38분 402번 버스와, 더 걷고 subwayEnd 에 도착하는
// 4호선 여정이다.
func bus402AndSubway(subwayEnd string, busTransfers int) *fakeOTP {
	return &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		bus := itineraryBetween("2026-09-15T14:00:00+09:00", "2026-09-15T14:38:00+09:00",
			otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1",
				TransitLeg: true, Start: "2026-09-15T14:00:00+09:00", End: "2026-09-15T14:38:00+09:00"})
		bus.Transfers = busTransfers
		subway := itineraryBetween("2026-09-15T14:00:00+09:00", subwayEnd,
			otp.Leg{Mode: "SUBWAY", Route: "서울4호선", TransitLeg: true, Start: "2026-09-15T14:00:00+09:00",
				End: subwayEnd})
		subway.WalkDistanceMeters = 500
		return []otp.Itinerary{bus, subway}, nil
	}}
}

func TestPlan(t *testing.T) {
	now := time.Date(2026, 9, 15, 14, 0, 0, 0, kst)
	fixedNow := func() time.Time { return now }

	t.Run("realtime_delay_reranks_candidates", func(t *testing.T) {
		checkPlanRealtimeDelayReranksCandidates(t, now, fixedNow)
	})

	t.Run("future_depart_skips_realtime", func(t *testing.T) { checkPlanFutureDepartSkipsRealtime(t, now, fixedNow) })

	t.Run("arrive_by_skips_realtime", func(t *testing.T) { checkPlanArriveBySkipsRealtime(t, now, fixedNow) })

	t.Run("cutoff_applied_after_realtime_delay", func(t *testing.T) {
		checkPlanCutoffAppliedAfterRealtimeDelay(t, now, fixedNow)
	})

	t.Run("missed_subway_transfer_delays_arrival_past_first_delay", func(t *testing.T) {
		checkPlanMissedSubwayTransferDelaysArrival(t, now, fixedNow)
	})

	t.Run("early_first_bus_keeps_timetabled_arrival_after_transfers", func(t *testing.T) {
		checkPlanEarlyFirstBusKeepsTimetabledArrival(t, now, fixedNow)
	})

	t.Run("crossing_wait_before_boarding_kept_after_realtime", func(t *testing.T) {
		checkPlanCrossingWaitBeforeBoardingKept(t, now, fixedNow)
	})
}

func checkPlanRealtimeDelayReranksCandidates(t *testing.T, now time.Time, fixedNow func() time.Time) {
	planner := &Planner{OTP: bus402AndSubway("2026-09-15T14:40:00+09:00", 0),
		Realtime: busCorrector(t, now, bus402InTenMinutes), Now: fixedNow}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil {
		t.Fatal(err)
	}
	// 402 는 10분 늦게 타서 총 48분, 4호선 40분이 앞선다.
	if len(itineraries) != 2 || itineraries[0].Legs[0].Route != "서울4호선" || !itineraries[1].Realtime ||
		itineraries[1].DepartInSeconds != 600 {
		t.Errorf("itineraries = %+v, want 서울4호선 first then realtime 402 with DepartInSeconds 600", itineraries)
	}
}

func checkPlanFutureDepartSkipsRealtime(t *testing.T, now time.Time, fixedNow func() time.Time) {
	planner := &Planner{OTP: bus402AndSubway("2026-09-15T14:40:00+09:00", 0),
		Realtime: busCorrector(t, now, bus402InTenMinutes), Now: fixedNow}
	depart := time.Date(2026, 9, 15, 15, 0, 0, 0, kst)
	itineraries, err := planner.Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam, Depart: &depart})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Legs[0].Route != "402" || itineraries[0].Realtime {
		t.Errorf("first = %+v, want timetabled 402", itineraries[0])
	}
}

func checkPlanArriveBySkipsRealtime(t *testing.T, now time.Time, fixedNow func() time.Time) {
	planner := &Planner{OTP: bus402AndSubway("2026-09-15T14:40:00+09:00", 0),
		Realtime: busCorrector(t, now, bus402InTenMinutes), Now: fixedNow}
	arrive := time.Date(2026, 9, 15, 15, 0, 0, 0, kst)
	itineraries, err := planner.Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam, Arrive: &arrive})
	if err != nil {
		t.Fatal(err)
	}
	if itineraries[0].Legs[0].Route != "402" || itineraries[0].Realtime {
		t.Errorf("first = %+v, want timetabled 402", itineraries[0])
	}
}

func checkPlanCutoffAppliedAfterRealtimeDelay(t *testing.T, now time.Time, fixedNow func() time.Time) {
	// 4호선 70분은 시간표 최선(402, 38분)보다 32분 느려 컷 밖이지만, 402 가 10분 늦어지면 22분 차이라 남는다.
	planner := &Planner{OTP: bus402AndSubway("2026-09-15T15:10:00+09:00", 1),
		Realtime: busCorrector(t, now, bus402InTenMinutes), Now: fixedNow}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 2 || itineraries[1].Legs[0].Route != "서울4호선" {
		t.Errorf("itineraries = %+v, err = %v, want 402 then 서울4호선", itineraries, err)
	}
}

func checkPlanMissedSubwayTransferDelaysArrival(t *testing.T, now time.Time, fixedNow func() time.Time) {
	// 첫 열차가 190초 늦어 환승 여유를 넘기면 둘째 열차는 다음 차(+300초) 기준이라 철도 직행 뒤로 밀린다.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"errorMessage":{"status":200,"code":"INFO-000","message":"ok"},"realtimeArrivalList":[
			 {"subwayId":"1004","trainLineNm":"불암산행 - 회현방면","barvlDt":"790","arvlCd":"99"}]}`))
	}))
	defer server.Close()
	after := func(seconds int) string {
		return now.Add(time.Duration(seconds) * time.Second).Format(time.RFC3339)
	}
	transfer := itineraryBetween(after(540), after(2160),
		otp.Leg{Mode: "WALK", DurationSeconds: 60, Start: after(540), End: after(600)},
		otp.Leg{Mode: "SUBWAY", Route: "서울4호선", RouteID: "seoul:RR_4", FromName: "서울(4호선)",
			NextStop: "회현(4호선)", TransitLeg: true, Start: after(600), End: after(1200)},
		otp.Leg{Mode: "WALK", DurationSeconds: 120, Start: after(1200), End: after(1320)},
		otp.Leg{Mode: "SUBWAY", Route: "서울3호선", RouteID: "seoul:RR_3", FromName: "충무로(3호선)", TransitLeg: true,
			Start: after(1500), End: after(2100), NextDepartures: []string{after(1800)}},
		otp.Leg{Mode: "WALK", DurationSeconds: 60, Start: after(2100), End: after(2160)})
	transfer.Transfers = 1
	direct := itineraryBetween(after(0), after(2600),
		otp.Leg{Mode: "RAIL", Route: "경부선", RouteID: "seoul:K_1", TransitLeg: true, Start: after(300),
			End: after(2600)})
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{transfer, direct}, nil
	}}
	corrector := &realtime.Corrector{Subway: &realtime.SubwayClient{Key: "s", HTTP: server.Client(), Base: server.URL},
		Patterns: &railpattern.Index{}, Now: fixedNow}
	planner := &Planner{OTP: fake, Realtime: corrector, Now: fixedNow}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 2 {
		t.Fatalf("itineraries = %d, err = %v, want 2", len(itineraries), err)
	}
	if itineraries[0].Legs[0].Route != "경부선" || itineraries[1].RealtimeDeltaSeconds != 300 ||
		itineraries[1].End != "2026-09-15T14:41:00+09:00" {
		t.Errorf("first route = %s, transfer delta = %v, end = %s, want 경부선, 300, 2026-09-15T14:41:00+09:00",
			itineraries[0].Legs[0].Route, itineraries[1].RealtimeDeltaSeconds, itineraries[1].End)
	}
}

func checkPlanEarlyFirstBusKeepsTimetabledArrival(t *testing.T, now time.Time, fixedNow func() time.Time) {
	// 첫 버스가 실시간으로 17.5분 일러도 뒤 환승은 시간표 차라 도착은 시간표 그대로고, 지하철 직행이 앞선다.
	corrector := busCorrector(t, now, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
		 {"stId":"1","arrmsg1":"2분후[1번째 전]","exps1":"120","arrmsg2":"11분후[6번째 전]","exps2":"660"}]}}`)
	after := func(seconds int) string {
		return now.Add(time.Duration(seconds) * time.Second).Format(time.RFC3339)
	}
	threeBuses := itineraryBetween(after(1410), after(6030),
		otp.Leg{Mode: "WALK", DurationSeconds: 300, Start: after(1410), End: after(1710)},
		otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1", TransitLeg: true,
			Start: after(1710), End: after(2910)},
		otp.Leg{Mode: "WALK", DurationSeconds: 120, Start: after(2910), End: after(3030)},
		otp.Leg{Mode: "BUS", Route: "B2", RouteID: "seoul:B_2", FromStopID: "seoul:BS_20", TransitLeg: true,
			Start: after(3150), End: after(4350)},
		otp.Leg{Mode: "WALK", DurationSeconds: 60, Start: after(4350), End: after(4410)},
		otp.Leg{Mode: "BUS", Route: "B3", RouteID: "seoul:B_3", FromStopID: "seoul:BS_30", TransitLeg: true,
			Start: after(4530), End: after(5730)},
		otp.Leg{Mode: "WALK", DurationSeconds: 300, Start: after(5730), End: after(6030)})
	threeBuses.Transfers = 2
	subway := itineraryBetween(after(0), after(5700),
		otp.Leg{Mode: "SUBWAY", Route: "2호선", RouteID: "seoul:RR_2", TransitLeg: true, Start: after(300),
			End: after(5400)})
	subway.WalkDistanceMeters = 500
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{threeBuses, subway}, nil
	}}
	planner := &Planner{OTP: fake, Realtime: corrector, Now: fixedNow}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 2 {
		t.Fatalf("itineraries = %d, err = %v, want 2", len(itineraries), err)
	}
	if itineraries[0].Legs[0].Route != "2호선" || !itineraries[1].Realtime || itineraries[1].RealtimeDeltaSeconds != 0 ||
		itineraries[1].End != "2026-09-15T15:40:30+09:00" {
		t.Errorf("first route = %s, bus realtime = %v, delta = %v, end = %s, "+
			"want 2호선, true, 0, 2026-09-15T15:40:30+09:00", itineraries[0].Legs[0].Route,
			itineraries[1].Realtime, itineraries[1].RealtimeDeltaSeconds, itineraries[1].End)
	}
}

func checkPlanCrossingWaitBeforeBoardingKept(t *testing.T, now time.Time, fixedNow func() time.Time) {
	index, polylineByName := crossingIndex(map[string]int{"a": 1})
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-15T14:00:00+09:00", "2026-09-15T14:30:00+09:00",
			walkLeg(polylineByName["a"], "2026-09-15T14:00:00+09:00", "2026-09-15T14:05:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1",
				TransitLeg: true, Start: "2026-09-15T14:08:00+09:00", End: "2026-09-15T14:30:00+09:00"})}, nil
	}}
	corrector := busCorrector(t, now, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
		 {"stId":"1","arrmsg1":"11분후[8번째 전]","exps1":"660","arrmsg2":"출발대기","exps2":"0"}]}}`)
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38, Realtime: corrector, Now: fixedNow}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	// 실시간 3분은 출발을 미루는 것(DepartInSeconds)이라 소요는 시간표 30분 + 횡단보도 38초 그대로다.
	got := itineraries[0]
	if !got.Realtime || got.RealtimeDeltaSeconds != 180 || got.DepartInSeconds != 180 ||
		got.CrossingWaitSeconds != 38 || got.DurationSeconds != 1838 {
		t.Errorf("Realtime, RealtimeDeltaSeconds, DepartInSeconds, CrossingWaitSeconds, DurationSeconds = "+
			"%v, %v, %v, %v, %v, want true, 180, 180, 38, 1838", got.Realtime, got.RealtimeDeltaSeconds,
			got.DepartInSeconds, got.CrossingWaitSeconds, got.DurationSeconds)
	}
}
