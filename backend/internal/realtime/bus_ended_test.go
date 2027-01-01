package realtime

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 첫 탑승 버스가 그 정류장에서 "운행종료" 인 후보는 뺀다. 운행종료로 빼는 것은 막차대(12:00~03:00) 탑승의 일반 버스뿐이다:
// 03:30 검색의 04:06 첫차 후보와 심야버스(N) 후보는 운행종료여도 남는다.
func TestCorrectorAdjustEndedBus(t *testing.T) {
	ctx := context.Background()

	t.Run("ended_bus_dropped_and_others_kept_in_order", func(t *testing.T) {
		checkAdjustEndedBusDroppedAndOthersKeptInOrder(t, ctx)
	})

	upstream := fixedResponse(t, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
	 {"stId":"1","arrmsg1":"운행종료","exps1":"0","arrmsg2":"운행종료","exps2":"0"}]}}`)
	client := &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL}
	dawn := time.Date(2026, 9, 15, 3, 30, 0, 0, now.Location())
	early := otp.Itinerary{Start: "2026-09-15T03:30:00+09:00", End: "2026-09-15T04:26:00+09:00", DurationSeconds: 3360,
		Legs: []otp.Leg{{Mode: "BUS", Route: "402", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1",
			TransitLeg: true, Start: "2026-09-15T04:06:00+09:00", End: "2026-09-15T04:26:00+09:00"}}}
	nightBus := itinerary(300, otp.Leg{Mode: "BUS", Route: "N26", RouteID: "seoul:B_100100063", FromStopID: "seoul:BS_1"})
	kept := []struct {
		name      string
		at        time.Time
		itinerary otp.Itinerary
	}{
		{"first_bus_before_last_bus_hours_kept", dawn, early},
		{"night_bus_kept", now, nightBus},
	}
	for _, testCase := range kept {
		t.Run(testCase.name, func(t *testing.T) {
			corrector := &Corrector{Bus: client, Now: func() time.Time { return testCase.at }}
			if out := corrector.Adjust(ctx, []otp.Itinerary{testCase.itinerary}); len(out) != 1 {
				t.Errorf("len(out)=%d, want 1", len(out))
			}
		})
	}
}

// 컨테이너 시계는 UTC 다. 그대로 시를 읽으면 첫차 전과 낮이 뒤바뀐다.
func TestTrustsBusEndedOnUTCClock(t *testing.T) {
	for _, testCase := range []struct {
		at   string
		want bool
	}{
		{"2026-09-14T18:30:00Z", false}, // KST 03:30
		{"2026-09-15T04:00:00Z", true},  // KST 13:00
	} {
		clock, err := time.Parse(time.RFC3339, testCase.at)
		if err != nil {
			t.Fatal(err)
		}
		if got := TrustsBusEnded("402", clock); got != testCase.want {
			t.Errorf("TrustsBusEnded(402, %s)=%v, want %v", testCase.at, got, testCase.want)
		}
	}
}

// 출발대기(아직 첫차 전)는 남긴다. 순서는 그대로.
func checkAdjustEndedBusDroppedAndOthersKeptInOrder(t *testing.T, ctx context.Context) {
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
