package realtime

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// beyondCap 은 앞을 도보 후보로 채워 itineraries 를 보정 상한(MaxItineraries) 밖에 둔다.
func beyondCap(itineraries ...otp.Itinerary) []otp.Itinerary {
	walkOnly := otp.Itinerary{Start: at(0), End: at(600), DurationSeconds: 600,
		Legs: []otp.Leg{{Mode: "WALK", DurationSeconds: 600}}}
	var out []otp.Itinerary
	for range maxItineraries {
		out = append(out, walkOnly)
	}
	return append(out, itineraries...)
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
