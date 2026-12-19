package realtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

var now = time.Date(2026, 9, 14, 14, 0, 0, 0, time.FixedZone("KST", 9*3600))

func at(seconds int) string {
	return now.Add(time.Duration(seconds) * time.Second).Format(time.RFC3339)
}

// 가짜 서울 버스 도착정보: 402 노선, 정류장 BS_1 은 첫 차 120초·둘째 차 660초, BS_2 는 출발대기(예측 없음).
func fakeBus(t *testing.T, calls *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if r.URL.Query().Get("busRouteId") != "100100063" || r.URL.Query().Get("serviceKey") != "k" {
			t.Errorf("bad query %s", r.URL.RawQuery)
		}
		w.Write([]byte(`{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
		 {"stId":"1","arrmsg1":"2분후[3번째 전]","exps1":"120","arrmsg2":"11분후[8번째 전]","exps2":"660"},
		 {"stId":"2","arrmsg1":"출발대기","exps1":"0","arrmsg2":"출발대기","exps2":"0"}]}}`))
	}))
}

func fakeSubway(t *testing.T, calls *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if !strings.Contains(r.URL.Path, "/api/subway/s/json/realtimeStationArrival/") {
			t.Errorf("bad path %s", r.URL.Path)
		}
		w.Write([]byte(`{"errorMessage":{"status":200,"code":"INFO-000","message":"ok"},"realtimeArrivalList":[
		 {"subwayId":"1004","trainLineNm":"불암산행 - 회현방면","barvlDt":"180","arvlCd":"99"},
		 {"subwayId":"1004","trainLineNm":"오이도행 - 숙대입구방면","barvlDt":"60","arvlCd":"99"},
		 {"subwayId":"1001","trainLineNm":"광운대행 - 시청방면","barvlDt":"0","arvlCd":"99"}]}`))
	}))
}

// fixedResponse 는 요청마다 body 를 그대로 돌려주는 가짜 상류다.
func fixedResponse(t *testing.T, body string) *httptest.Server {
	upstream := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }),
	)
	t.Cleanup(upstream.Close)
	return upstream
}

func itinerary(access float64, leg otp.Leg) otp.Itinerary {
	board := int(access) + 9*60 // 시간표상 탑승 = 접근 후 9분 대기
	leg.Start, leg.End, leg.TransitLeg = at(board), at(board+1200), true
	return otp.Itinerary{Start: at(0), End: at(board + 1200), DurationSeconds: float64(board + 1200),
		Legs: []otp.Leg{{Mode: "WALK", DurationSeconds: access, Start: at(0), End: at(int(access))}, leg}}
}

// beyondCap 은 앞을 도보 후보로 채워 itineraries 를 보정 상한(MaxItineraries) 밖에 둔다.
func beyondCap(itineraries ...otp.Itinerary) []otp.Itinerary {
	walkOnly := otp.Itinerary{Start: at(0), End: at(600), DurationSeconds: 600,
		Legs: []otp.Leg{{Mode: "WALK", DurationSeconds: 600}}}
	var out []otp.Itinerary
	for range MaxItineraries {
		out = append(out, walkOnly)
	}
	return append(out, itineraries...)
}

func TestCorrectorAdjust(t *testing.T) {
	bus := otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1"}
	noPrediction := otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_2"}
	line4 := otp.Leg{Mode: "SUBWAY", Route: "서울4호선", RouteID: "seoul:RR_4", FromName: "서울(4호선)",
		NextStop: "회현(4호선)"}
	line1 := otp.Leg{Mode: "SUBWAY", Route: "서울1호선", FromName: "서울(1호선)", NextStop: "시청(1호선)"}

	t.Run("earlier_bus_moves_boarding_and_end_but_not_start", func(t *testing.T) {
		checkAdjustEarlierBusMovesBoardingAndEndButNotStart(t, bus)
	})
	t.Run("first_boarding_leg_lists_arrivals_including_missed_bus", func(t *testing.T) {
		checkAdjustFirstBoardingLegListsArrivalsIncludingMissedBus(t, bus)
	})
	t.Run("bus_stop_without_prediction_left_uncorrected", func(t *testing.T) {
		checkAdjustBusStopWithoutPredictionLeftUncorrected(t, noPrediction)
	})
	t.Run("same_bus_route_reuses_cached_arrivals", func(t *testing.T) {
		checkAdjustSameBusRouteReusesCachedArrivals(t, bus, noPrediction)
	})
	t.Run("subway_train_matched_by_line_and_direction", func(t *testing.T) {
		checkAdjustSubwayTrainMatchedByLineAndDirection(t, line4)
	})
	t.Run("subway_train_without_eta_left_uncorrected", func(t *testing.T) {
		checkAdjustSubwayTrainWithoutETALeftUncorrected(t, line1)
	})
	t.Run("same_station_reuses_cached_arrivals", func(t *testing.T) {
		checkAdjustSameStationReusesCachedArrivals(t, line4, line1)
	})
	t.Run("arrivals_sorted_before_choosing_train", func(t *testing.T) {
		checkAdjustArrivalsSortedBeforeChoosingTrain(t, line4, line1)
	})
	t.Run("later_bus_delays_departure_and_keeps_duration", checkAdjustLaterBusDelaysDepartureAndKeepsDuration)
	t.Run("entry_gap_before_first_leg_counts_as_access", func(t *testing.T) {
		checkAdjustEntryGapBeforeFirstLegCountsAsAccess(t, bus)
	})
	t.Run("via_transfer_slack_counts_as_access", func(t *testing.T) {
		checkAdjustViaTransferSlackCountsAsAccess(t, line4)
	})
}

// 정류장까지 5분 → 2분 뒤 차는 놓치고 11분 뒤 차를 탄다. 시간표(14분)보다 3분 빠르므로 delta = -180.
// 출발은 now 보다 앞설 수 없으니 그대로(정류장 대기가 3분 줄어든다) → 소요 2040−180 = 1860.
func checkAdjustEarlierBusMovesBoardingAndEndButNotStart(t *testing.T, bus otp.Leg) {
	var calls int32
	upstream := fakeBus(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
	got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(300, bus)})[0]
	if !got.Realtime || got.RealtimeDeltaSeconds != -180 || got.DurationSeconds != 1860 || got.Start != at(0) ||
		got.Legs[0].Start != at(0) || got.Legs[1].Start != at(660) || got.End != at(1860) {
		t.Fatalf("탑승 leg·종료는 delta 만큼, 접근 도보·출발은 그대로: %+v", got)
	}
}

func checkAdjustFirstBoardingLegListsArrivalsIncludingMissedBus(t *testing.T, bus otp.Leg) {
	var calls int32
	upstream := fakeBus(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
	got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(300, bus)})[0]
	if want := []int{120, 660}; !reflect.DeepEqual(got.Legs[1].RealtimeArrivalsSeconds, want) {
		t.Fatalf("RealtimeArrivalsSeconds = %v, want %v", got.Legs[1].RealtimeArrivalsSeconds, want)
	}
}

func checkAdjustBusStopWithoutPredictionLeftUncorrected(t *testing.T, noPrediction otp.Leg) {
	var calls int32
	upstream := fakeBus(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
	if got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(0, noPrediction)})[0]; got.Realtime {
		t.Fatalf("예측 없음 → 무보정: %+v", got)
	}
}

func checkAdjustSameBusRouteReusesCachedArrivals(t *testing.T, bus otp.Leg, noPrediction otp.Leg) {
	var calls int32
	upstream := fakeBus(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
	corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(300, bus)})
	corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(300, noPrediction)})
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("calls=%d, want 1", got)
	}
}

// 접근 1분, 회현방면 4호선 열차 180초 → 시간표(10분)보다 7분 빠름.
func checkAdjustSubwayTrainMatchedByLineAndDirection(t *testing.T, line4 otp.Leg) {
	var calls int32
	upstream := fakeSubway(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{Subway: &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now }}
	if got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(60, line4)})[0]; !got.Realtime ||
		got.RealtimeDeltaSeconds != -420 {
		t.Fatalf("지하철 보정: %+v", got)
	}
}

// 1호선(barvlDt 0, 진입 전) 은 예측 없음 → 무보정.
func checkAdjustSubwayTrainWithoutETALeftUncorrected(t *testing.T, line1 otp.Leg) {
	var calls int32
	upstream := fakeSubway(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{Subway: &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now }}
	if got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(0, line1)})[0]; got.Realtime {
		t.Fatalf("미정 열차는 무보정: %+v", got)
	}
}

func checkAdjustSameStationReusesCachedArrivals(t *testing.T, line4 otp.Leg, line1 otp.Leg) {
	var calls int32
	upstream := fakeSubway(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{Subway: &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now }}
	corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(60, line4)})
	corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(60, line1)})
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("calls=%d, want 1", got)
	}
}

// 상류 API 의 응답 순서는 보장되지 않는다.
func checkAdjustArrivalsSortedBeforeChoosingTrain(t *testing.T, line4 otp.Leg, line1 otp.Leg) {
	upstream := fixedResponse(t, `{"errorMessage":{"status":200,"code":"INFO-000","message":"ok"},"realtimeArrivalList":[
	 {"subwayId":"1004","trainLineNm":"불암산행 - 회현방면","barvlDt":"600","arvlCd":"99"},
	 {"subwayId":"1004","trainLineNm":"불암산행 - 회현방면","barvlDt":"180","arvlCd":"99"}]}`)
	corrector := &Corrector{Subway: &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now }}
	got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(60, line1)})[0]
	got = corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(60, line4)})[0]
	if got.Legs[1].Start != at(180) || !reflect.DeepEqual(got.Legs[1].RealtimeArrivalsSeconds, []int{180, 600}) {
		t.Fatalf("이른 열차 선택과 시간순 목록이 필요함: %+v", got.Legs[1])
	}
}

// 실시간 차가 시간표보다 늦으면 출발도 그만큼 늦춘다(소요시간은 그대로, 출발 대기만 늘어난다).
func checkAdjustLaterBusDelaysDepartureAndKeepsDuration(t *testing.T) {
	upstream := fixedResponse(t, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
	 {"stId":"1","arrmsg1":"15분후[9번째 전]","exps1":"900","arrmsg2":"출발대기","exps2":"0"}]}}`)
	corrector := &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
	later := otp.Leg{Mode: "BUS", RouteID: "seoul:B_1", FromStopID: "seoul:BS_1"}
	got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(60, later)})[0] // 시간표 탑승 600초, 실시간 900초
	if got.RealtimeDeltaSeconds != 300 || got.Start != at(300) || got.Legs[0].Start != at(300) ||
		got.Legs[1].Start != at(900) || got.DurationSeconds != 1800 || got.End != at(2100) {
		t.Fatalf("출발·접근·탑승·도착 +300초, 소요시간은 그대로: %+v", got)
	}
}

// 역 앵커링은 여정 Start 를 첫 탑승 leg 보다 앞당겨 역 진입 틈을 둔다(route.applyStationSlack). 그 틈 안에 오는 차는 못 탄다:
// 진입 3분인데 2분 뒤 차 → 놓치고 11분 뒤 차. 시간표 탑승(3분)보다 8분 늦으니 출발도 +8분.
func checkAdjustEntryGapBeforeFirstLegCountsAsAccess(t *testing.T, bus otp.Leg) {
	var calls int32
	upstream := fakeBus(t, &calls)
	defer upstream.Close()
	corrector := &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
	anchored := bus
	anchored.TransitLeg, anchored.Start, anchored.End = true, at(180), at(1380)
	in := otp.Itinerary{Start: at(0), End: at(1380), DurationSeconds: 1380, Legs: []otp.Leg{anchored}}
	got := corrector.Adjust(context.Background(), []otp.Itinerary{in})[0]
	if got.Legs[0].Start != at(660) || got.Start != at(480) || got.RealtimeDeltaSeconds != 480 {
		t.Fatalf("2분 뒤 차는 진입 틈 안이라 놓쳐야: %+v", got)
	}
}

// 첫 탑승 앞 도보가 앵커링된 경유지에 닿으면 접근시간에 환승 여유 120초를 더해, 그 안에 오는 차는 못 탄다.
func checkAdjustViaTransferSlackCountsAsAccess(t *testing.T, line4 otp.Leg) {
	boarding := line4
	boarding.TransitLeg, boarding.Start, boarding.End = true, at(720), at(1300)
	in := otp.Itinerary{Start: at(0), End: at(1300), DurationSeconds: 1300, Legs: []otp.Leg{
		{Mode: "WALK", DurationSeconds: 600, Start: at(0), End: at(600), ViaTransferSeconds: 120}, boarding}}
	got := line4Arrival(t, 660).Adjust(context.Background(), []otp.Itinerary{in})[0]
	if got.Realtime || got.Legs[1].Start != at(720) {
		t.Fatalf("660초 열차는 접근 720초 안이라 못 탄다: start=%s realtime=%v", got.Legs[1].Start, got.Realtime)
	}
}

// 첫 탑승 버스가 그 정류장에서 "운행종료" 인 후보는 뺀다. 운행종료로 빼는 것은 막차대(12:00~03:00) 탑승의 일반 버스뿐이다:
// 03:30 검색의 04:06 첫차 후보와 심야버스(N) 후보는 운행종료여도 남는다. 보정 상한(MaxItineraries) 밖 후보에도 같은 규칙을 쓴다.
func TestEndedDrops(t *testing.T) {
	ctx := context.Background()

	t.Run("ended_bus_dropped_and_others_kept_in_order", func(t *testing.T) {
		checkEndedDropsEndedBusDroppedAndOthersKeptInOrder(t, ctx)
	})

	upstream := fixedResponse(t, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
	 {"stId":"1","arrmsg1":"운행종료","exps1":"0","arrmsg2":"운행종료","exps2":"0"},
	 {"stId":"2","arrmsg1":"10분후[3번째 전]","exps1":"600","arrmsg2":"","exps2":""}]}}`)
	client := &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL}
	dawn := time.Date(2026, 9, 15, 3, 30, 0, 0, now.Location())
	early := otp.Itinerary{Start: "2026-09-15T03:30:00+09:00", End: "2026-09-15T04:26:00+09:00", DurationSeconds: 3360,
		Legs: []otp.Leg{{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1",
			TransitLeg: true, Start: "2026-09-15T04:06:00+09:00", End: "2026-09-15T04:26:00+09:00"}}}
	nightBus := itinerary(300, otp.Leg{Mode: "BUS", Route: "N26", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1"})
	kept := []struct {
		name        string
		at          time.Time
		itineraries []otp.Itinerary
		want        int
	}{
		{"first_bus_before_last_bus_hours_kept_within_cap", dawn, []otp.Itinerary{early}, 1},
		{"first_bus_before_last_bus_hours_kept_beyond_cap", dawn, beyondCap(early), 9},
		{"night_bus_kept_within_cap", now, []otp.Itinerary{nightBus}, 1},
		{"night_bus_kept_beyond_cap", now, beyondCap(nightBus), 9},
	}
	for _, testCase := range kept {
		t.Run(testCase.name, func(t *testing.T) {
			corrector := &Corrector{Bus: client, Now: func() time.Time { return testCase.at }}
			if out := corrector.Adjust(ctx, testCase.itineraries); len(out) != testCase.want {
				t.Errorf("len(out)=%d, want %d", len(out), testCase.want)
			}
		})
	}

	t.Run("beyond_cap_ended_dropped_and_running_left_uncorrected", func(t *testing.T) {
		checkEndedDropsBeyondCapEndedDroppedAndRunningLeftUncorrected(t, ctx, client)
	})
}

// 출발대기(아직 첫차 전)는 남긴다. 순서는 그대로.
func checkEndedDropsEndedBusDroppedAndOthersKeptInOrder(t *testing.T, ctx context.Context) {
	upstream := fixedResponse(t, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
	 {"stId":"1","arrmsg1":"운행종료","exps1":"0","arrmsg2":"운행종료","exps2":"0"},
	 {"stId":"2","arrmsg1":"출발대기","exps1":"0","arrmsg2":"출발대기","exps2":"0"}]}}`)
	corrector := &Corrector{
		Bus: &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL},
		Now: func() time.Time { return now },
	}
	ended := otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1"}
	waiting := otp.Leg{Mode: "BUS", Route: "402-대기", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_2"}
	walkOnly := otp.Itinerary{Start: at(0), End: at(600), DurationSeconds: 600,
		Legs: []otp.Leg{{Mode: "WALK", DurationSeconds: 600}}}
	out := corrector.Adjust(ctx, []otp.Itinerary{itinerary(300, ended), itinerary(300, waiting), walkOnly})
	if len(out) != 2 || out[0].Legs[1].Route != "402-대기" || out[1].DurationSeconds != 600 {
		t.Fatalf("운행종료 후보만 빠져야: %+v", out)
	}
}

func checkEndedDropsBeyondCapEndedDroppedAndRunningLeftUncorrected(
	t *testing.T,
	ctx context.Context,
	client *BusClient,
) {
	corrector := &Corrector{Bus: client, Now: func() time.Time { return now }}
	running := itinerary(300, otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_2"})
	ended := itinerary(300, otp.Leg{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1"})
	out := corrector.Adjust(ctx, beyondCap(running, ended))
	if len(out) != 9 || out[8].Legs[1].FromStopID != "seoul:BS_2" || out[8].Realtime {
		t.Fatalf("상한 밖: 운행종료만 빠지고 나머지는 보정 없이 남아야: %+v", out)
	}
}

func TestBusClientArrival(t *testing.T) {
	ctx := context.Background()
	upstream := fixedResponse(t, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
	 {"stId":"1","arrmsg1":"곧 도착","exps1":"0","arrmsg2":"","exps2":""},
	 {"stId":"2","arrmsg1":"운행종료","exps1":"0","arrmsg2":"운행종료","exps2":"0"}]}}`)

	t.Run("arriving_soon_with_zero_seconds_kept_as_zero", func(t *testing.T) {
		client := &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL}
		got, found, err := client.Arrival(ctx, "100100063", "1")
		if want := (BusArrival{ExpectedSeconds: []int{0}}); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("Arrival = %+v, %v, %v; want %+v, true, nil", got, found, err, want)
		}
	})
	t.Run("ended_service_has_no_eta_and_marks_ended", func(t *testing.T) {
		client := &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL}
		got, found, err := client.Arrival(ctx, "100100063", "2")
		want := BusArrival{ExpectedSeconds: []int{}, Ended: true}
		if err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("Arrival = %+v, %v, %v; want %+v, true, nil", got, found, err, want)
		}
	})

	// 캐시된 상대 ETA 는 조회 시각 기준이다. 30초 안에 다시 쓰면 경과시간을 빼야 같은 차를 같은 절대 시각으로 본다.
	// 경과시간은 벽시계로 잰다.
	t.Run("cached_eta_subtracts_elapsed_seconds", func(t *testing.T) {
		var calls int32
		cached := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&calls, 1)
			w.Write([]byte(`{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
			 {"stId":"1","arrmsg1":"10분후[6번째 전]","exps1":"600","arrmsg2":"출발대기","exps2":"0"}]}}`))
		}))
		defer cached.Close()
		client := &BusClient{Key: "k", HTTP: cached.Client(), Base: cached.URL}
		client.Arrival(ctx, "1", "1")
		time.Sleep(1200 * time.Millisecond)
		got, _, err := client.Arrival(ctx, "1", "1")
		if err != nil || !reflect.DeepEqual(got.ExpectedSeconds, []int{599}) || atomic.LoadInt32(&calls) != 1 {
			t.Fatalf("ExpectedSeconds=%v err=%v calls=%d, want [599], nil, 1", got.ExpectedSeconds, err, calls)
		}
	})
}

func TestSubwayClientTrains(t *testing.T) {
	t.Run("train_line_names_parsed_to_next_stop", func(t *testing.T) {
		upstream := fixedResponse(t, `{"errorMessage":{"status":200,"code":"INFO-000","message":"ok"},"realtimeArrivalList":[
		 {"subwayId":"1065","trainLineNm":"인천공항2터미널행 - 공덕방면 (급행) (막차)","barvlDt":"120","arvlCd":"99"},
		 {"subwayId":"1065","trainLineNm":"서울","barvlDt":"0","arvlCd":"99"}]}`)
		client := &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL}
		got, err := client.Trains(context.Background(), "서울")
		want := []SubwayTrain{{SubwayID: "1065", NextStop: "공덕", ETASeconds: 120, Known: true},
			{SubwayID: "1065", NextStop: "", ETASeconds: 0, Known: false}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Trains = %+v, %v; want %+v, nil", got, err, want)
		}
	})
}
