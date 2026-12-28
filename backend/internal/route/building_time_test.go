package route

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// withBuildingSeconds 는 point 에 건물 안에서 걸리는 시간을 넣은 지점이다.
func withBuildingSeconds(point Point, seconds int) Point {
	point.BuildingSeconds = seconds
	return point
}

// everyFourMinutesOTP 는 14:00 부터 4분마다 정류장 1 에서 떠나 20분 뒤 내리는 402번 가운데 요청 시각 뒤 첫 차를 돌려준다.
// 시각이 없는 요청은 14:00 요청으로 본다.
func everyFourMinutesOTP() *fakeOTP {
	const interval = 4 * time.Minute
	first := time.Date(2026, 9, 15, 14, 0, 0, 0, kst)
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		start := first
		if request.Depart != nil {
			start = first.Add((request.Depart.Sub(first) + interval - 1).Truncate(interval))
		}
		startText, endText := start.Format(time.RFC3339), start.Add(20*time.Minute).Format(time.RFC3339)
		bus := ride("402", startText, endText)
		bus.RouteID, bus.FromStopID = "seoul:B_100100063", "seoul:BS_1"
		return []otp.Itinerary{itineraryBetween(startText, endText, bus)}, nil
	}}
}

func TestToOutdoorTimes(t *testing.T) {
	now := time.Date(2026, 9, 15, 14, 0, 0, 0, kst)
	cases := []struct {
		name                string
		depart              *time.Time
		modes               []SegmentMode
		wantDepartInSeconds float64
	}{
		{"depart_now_skips_bus_before_outdoors", nil, nil, 180},
		{"depart_at_skips_bus_before_outdoors", &now, nil, 0},
		{"segmented_depart_now_skips_bus_before_outdoors", nil, []SegmentMode{ModeTransit}, 180},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			planner := &Planner{OTP: everyFourMinutesOTP(), Now: func() time.Time { return now }}
			itineraries, err := planner.Plan(context.Background(), PlanRequest{Depart: testCase.depart, Modes: testCase.modes,
				Origin: withBuildingSeconds(seoul, 300), Destination: withBuildingSeconds(gangnam, 120)})
			if err != nil {
				t.Fatal(err)
			}
			// 14:00 에 나서 300초 뒤 밖에 나오면 14:04 차는 못 타고 14:08 차를 탄다. 도착지에서는 120초 올라간다.
			got := itineraries[0]
			if got.Legs[0].Start != "2026-09-15T14:08:00+09:00" || got.Start != "2026-09-15T14:03:00+09:00" ||
				got.End != "2026-09-15T14:30:00+09:00" || got.DurationSeconds != 1620 ||
				got.DepartInSeconds != testCase.wantDepartInSeconds {
				t.Errorf("itinerary = %+v, want the 14:08 bus from 14:03 to 14:30 with DepartInSeconds %v",
					got, testCase.wantDepartInSeconds)
			}
		})
	}

	t.Run("arrive_by_ends_at_arrive_inside_building", checkToOutdoorTimesArriveBy)
}

func checkToOutdoorTimesArriveBy(t *testing.T) {
	// 09:00 까지 300초 올라가야 하므로 08:55 까지 건물 앞에 닿는다. 마지막 도보의 횡단보도 대기 60초를 더하면 그 시각에 꼭 맞춰 온
	// 402번은 늦고, 2분 이른 740번만 남는다.
	index, polylineByName := crossingIndex(map[string]int{"w": 2})
	walk := func(start, end string) otp.Leg {
		return otp.Leg{Mode: "WALK", Polyline: polylineByName["w"], Start: start, End: end}
	}
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.Arrive.Format(time.RFC3339) != "2026-10-05T08:55:00+09:00" {
			return nil, otp.ErrNoRoute
		}
		return []otp.Itinerary{
			itineraryBetween("2026-10-05T08:30:00+09:00", "2026-10-05T08:55:00+09:00",
				ride("402", "2026-10-05T08:30:00+09:00", "2026-10-05T08:50:00+09:00"),
				walk("2026-10-05T08:50:00+09:00", "2026-10-05T08:55:00+09:00")),
			itineraryBetween("2026-10-05T08:28:00+09:00", "2026-10-05T08:53:00+09:00",
				ride("740", "2026-10-05T08:28:00+09:00", "2026-10-05T08:48:00+09:00"),
				walk("2026-10-05T08:48:00+09:00", "2026-10-05T08:53:00+09:00")),
		}, nil
	}}
	arrive := time.Date(2026, 10, 5, 9, 0, 0, 0, kst)
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 30,
		Now: func() time.Time { return time.Date(2026, 10, 5, 7, 0, 0, 0, kst) }}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Arrive: &arrive,
		Origin: withBuildingSeconds(seoul, 120), Destination: withBuildingSeconds(gangnam, 300)})
	if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Route != "740" ||
		itineraries[0].Start != "2026-10-05T08:26:00+09:00" || itineraries[0].End != "2026-10-05T08:59:00+09:00" {
		t.Errorf("itineraries = %+v, err = %v, want only 740 from 08:26 to 08:59", itineraries, err)
	}
}

func TestAddBuildingTimes(t *testing.T) {
	t.Run("realtime_bus_before_outdoors_not_boarded", func(t *testing.T) {
		// 14:04 와 14:11 에 오는 402번 가운데 밖에 나오는 14:05 뒤의 차를 탄다.
		now := time.Date(2026, 9, 15, 14, 0, 0, 0, kst)
		corrector := busCorrector(t, now, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
			 {"stId":"1","arrmsg1":"4분후[2번째 전]","exps1":"240","arrmsg2":"11분후[6번째 전]","exps2":"660"}]}}`)
		planner := &Planner{OTP: everyFourMinutesOTP(), Realtime: corrector, Now: func() time.Time { return now }}
		itineraries, err := planner.Plan(context.Background(),
			PlanRequest{Origin: withBuildingSeconds(seoul, 300), Destination: gangnam})
		if err != nil {
			t.Fatal(err)
		}
		got := itineraries[0]
		if !got.Realtime || got.Legs[0].Start != "2026-09-15T14:11:00+09:00" ||
			got.Start != "2026-09-15T14:06:00+09:00" || got.DepartInSeconds != 360 {
			t.Errorf("itinerary = %+v, want realtime 402 at 14:11 leaving at 14:06", got)
		}
	})

	t.Run("replan_after_missed_bus_adds_each_building_time_once", func(t *testing.T) {
		// 470 을 타려면 08:39:36 에는 밖에 있어야 하는데 08:39:37 에 나온다. 다시 찾은 750 은 09:20 에 내린다.
		depart := time.Date(2026, 10, 5, 8, 34, 37, 0, kst)
		itineraries, err := newMissedBusPlanner().Plan(context.Background(), PlanRequest{Depart: &depart,
			Origin: withBuildingSeconds(seoul, 300), Destination: withBuildingSeconds(gangnam, 120)})
		if err != nil || len(itineraries) != 1 {
			t.Fatalf("itineraries = %+v, err = %v, want one", itineraries, err)
		}
		got := itineraries[0]
		if !got.Replanned || got.Legs[1].Route != "750" || got.Start != "2026-10-05T08:36:00+09:00" ||
			got.End != "2026-10-05T09:22:00+09:00" || got.DurationSeconds != 2760 {
			t.Errorf("itinerary = %+v, want replanned 750 from 08:36 to 09:22 in 2760s", got)
		}
	})
}
