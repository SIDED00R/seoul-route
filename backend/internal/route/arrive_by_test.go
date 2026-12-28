package route

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// planArriveBy 는 9시 도착 요청을 보낸다. OTP 는 전체 수단 탐색에만 answer 의 여정을 돌려준다.
func planArriveBy(t *testing.T, planner *Planner, answer func() []otp.Itinerary) ([]otp.Itinerary, error) {
	t.Helper()
	planner.OTP = &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.Modes.TransitOnly {
			return nil, otp.ErrNoRoute
		}
		return answer(), nil
	}}
	planner.Now = func() time.Time { return time.Date(2026, 10, 5, 7, 0, 0, 0, kst) }
	arrive := time.Date(2026, 10, 5, 9, 0, 0, 0, kst)
	return planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam, Arrive: &arrive})
}

func ride(route, start, end string) otp.Leg {
	return otp.Leg{Mode: "BUS", Route: route, FromName: "A", ToName: "B", TransitLeg: true, Start: start, End: end}
}

func TestByArrival(t *testing.T) {
	t.Run("end_after_arrive_dropped_end_at_arrive_kept", func(t *testing.T) {
		itineraries, err := planArriveBy(t, &Planner{}, func() []otp.Itinerary {
			return []otp.Itinerary{
				itineraryBetween("2026-10-05T08:30:00+09:00", "2026-10-05T09:00:00+09:00",
					ride("402", "2026-10-05T08:30:00+09:00", "2026-10-05T09:00:00+09:00")),
				itineraryBetween("2026-10-05T08:35:00+09:00", "2026-10-05T09:01:00+09:00",
					ride("740", "2026-10-05T08:35:00+09:00", "2026-10-05T09:01:00+09:00")),
			}
		})
		if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Route != "402" {
			t.Errorf("itineraries = %+v, err = %v, want only 402", itineraries, err)
		}
	})

	t.Run("later_pushed_past_arrive_by_crossing_wait_keeps_earlier", func(t *testing.T) {
		// 같은 구간 열의 늦은 여정(08:59 도착)은 마지막 도보 대기 120초로 09:01 이 돼 빠지고 이른 여정이 남는다.
		index, polylineByName := crossingIndex(map[string]int{"w": 4})
		walk := func(start, end string) otp.Leg {
			return otp.Leg{Mode: "WALK", Polyline: polylineByName["w"], Start: start, End: end}
		}
		itineraries, err := planArriveBy(t, &Planner{Crossings: index, CrossingSeconds: 30}, func() []otp.Itinerary {
			return []otp.Itinerary{
				itineraryBetween("2026-10-05T08:30:00+09:00", "2026-10-05T08:59:00+09:00",
					ride("402", "2026-10-05T08:30:00+09:00", "2026-10-05T08:52:00+09:00"),
					walk("2026-10-05T08:52:00+09:00", "2026-10-05T08:59:00+09:00")),
				itineraryBetween("2026-10-05T08:20:00+09:00", "2026-10-05T08:52:00+09:00",
					ride("402", "2026-10-05T08:20:00+09:00", "2026-10-05T08:45:00+09:00"),
					walk("2026-10-05T08:45:00+09:00", "2026-10-05T08:52:00+09:00")),
			}
		})
		if err != nil || len(itineraries) != 1 || itineraries[0].Start != "2026-10-05T08:20:00+09:00" {
			t.Errorf("itineraries = %+v, err = %v, want one starting 2026-10-05T08:20:00+09:00", itineraries, err)
		}
	})

	t.Run("leaving_building_before_now_dropped_leaving_now_kept", checkByArrivalDropsPastDepartures)
}

// checkByArrivalDropsPastDepartures: 지금은 8시 30분이고 건물을 나오는 데 5분이 걸린다.
func checkByArrivalDropsPastDepartures(t *testing.T) {
	planner := &Planner{
		OTP: &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
			if request.Modes.TransitOnly {
				return nil, otp.ErrNoRoute
			}
			return []otp.Itinerary{
				itineraryBetween("2026-10-05T08:34:00+09:00", "2026-10-05T08:55:00+09:00",
					ride("402", "2026-10-05T08:34:00+09:00", "2026-10-05T08:55:00+09:00")),
				itineraryBetween("2026-10-05T08:35:00+09:00", "2026-10-05T08:58:00+09:00",
					ride("740", "2026-10-05T08:35:00+09:00", "2026-10-05T08:58:00+09:00")),
			}, nil
		}},
		Now: func() time.Time { return time.Date(2026, 10, 5, 8, 30, 0, 0, kst) },
	}
	origin := seoul
	origin.BuildingSeconds = 300
	arrive := time.Date(2026, 10, 5, 9, 0, 0, 0, kst)
	request := PlanRequest{Origin: origin, Destination: gangnam, Arrive: &arrive}
	itineraries, err := planner.Plan(context.Background(), request)
	if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Route != "740" {
		t.Errorf("itineraries = %+v, err = %v, want only 740", itineraries, err)
	}
}

func TestArriveCrossings(t *testing.T) {
	t.Run("walk_only_departs_earlier_by_wait", checkArriveCrossingsWalkOnlyDepartsEarlier)

	t.Run("missed_first_boarding_departs_earlier_by_overflow", checkArriveCrossingsMissedFirstBoarding)

	t.Run("missed_transfer_drops_later_keeps_earlier", checkArriveCrossingsMissedTransferDropsLater)

	t.Run("missed_transfer_after_departing_earlier_drops_later", checkArriveCrossingsMissedTransferAfterDeparting)
}

func checkArriveCrossingsWalkOnlyDepartsEarlier(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"w": 2})
	itineraries, err := planArriveBy(t, &Planner{Crossings: index, CrossingSeconds: 30}, func() []otp.Itinerary {
		return []otp.Itinerary{itineraryBetween("2026-10-05T08:40:00+09:00", "2026-10-05T09:00:00+09:00",
			otp.Leg{Mode: "WALK", Polyline: polylineByName["w"], DurationSeconds: 1200,
				Start: "2026-10-05T08:40:00+09:00", End: "2026-10-05T09:00:00+09:00"})}
	})
	if err != nil || len(itineraries) != 1 || itineraries[0].Start != "2026-10-05T08:39:00+09:00" ||
		itineraries[0].End != "2026-10-05T09:00:00+09:00" {
		t.Errorf("itineraries = %+v, err = %v, want 08:39~09:00", itineraries, err)
	}
}

func checkArriveCrossingsMissedFirstBoarding(t *testing.T) {
	// 대기 120초, 탑승까지 여유 60초 → 60초 일찍 출발
	index, polylineByName := crossingIndex(map[string]int{"w": 4})
	itineraries, err := planArriveBy(t, &Planner{Crossings: index, CrossingSeconds: 30}, func() []otp.Itinerary {
		return []otp.Itinerary{itineraryBetween("2026-10-05T08:30:00+09:00", "2026-10-05T08:58:00+09:00",
			otp.Leg{Mode: "WALK", Polyline: polylineByName["w"], Start: "2026-10-05T08:30:00+09:00",
				End: "2026-10-05T08:40:00+09:00"},
			ride("402", "2026-10-05T08:41:00+09:00", "2026-10-05T08:55:00+09:00"),
			otp.Leg{Mode: "WALK", Start: "2026-10-05T08:55:00+09:00", End: "2026-10-05T08:58:00+09:00"})}
	})
	if err != nil || len(itineraries) != 1 || itineraries[0].Start != "2026-10-05T08:29:00+09:00" ||
		itineraries[0].End != "2026-10-05T08:58:00+09:00" {
		t.Fatalf("itineraries = %+v, err = %v, want 08:29~08:58", itineraries, err)
	}
	if walk := itineraries[0].Legs[0]; walk.Start != "2026-10-05T08:29:00+09:00" ||
		walk.End != "2026-10-05T08:39:00+09:00" {
		t.Errorf("first walk = %s~%s, want 08:29~08:39", walk.Start, walk.End)
	}
}

func checkArriveCrossingsMissedTransferDropsLater(t *testing.T) {
	// 늦은 여정은 환승 도보 대기 120초가 여유 60초를 넘겨 빠지고, 여유 8분인 이른 여정이 남는다.
	index, polylineByName := crossingIndex(map[string]int{"w": 4})
	walk := func(start, end string) otp.Leg {
		return otp.Leg{Mode: "WALK", Polyline: polylineByName["w"], Start: start, End: end}
	}
	itineraries, err := planArriveBy(t, &Planner{Crossings: index, CrossingSeconds: 30}, func() []otp.Itinerary {
		return []otp.Itinerary{
			itineraryBetween("2026-10-05T08:20:00+09:00", "2026-10-05T08:58:00+09:00",
				ride("402", "2026-10-05T08:20:00+09:00", "2026-10-05T08:35:00+09:00"),
				walk("2026-10-05T08:35:00+09:00", "2026-10-05T08:37:00+09:00"),
				ride("740", "2026-10-05T08:38:00+09:00", "2026-10-05T08:58:00+09:00")),
			itineraryBetween("2026-10-05T08:10:00+09:00", "2026-10-05T08:50:00+09:00",
				ride("402", "2026-10-05T08:10:00+09:00", "2026-10-05T08:25:00+09:00"),
				walk("2026-10-05T08:25:00+09:00", "2026-10-05T08:27:00+09:00"),
				ride("740", "2026-10-05T08:35:00+09:00", "2026-10-05T08:50:00+09:00")),
		}
	})
	if err != nil || len(itineraries) != 1 || itineraries[0].Start != "2026-10-05T08:10:00+09:00" {
		t.Errorf("itineraries = %+v, err = %v, want one starting 2026-10-05T08:10:00+09:00", itineraries, err)
	}
}

func checkArriveCrossingsMissedTransferAfterDeparting(t *testing.T) {
	// 늦은 여정은 첫 탑승에 맞춰 앞당겨도 환승 도보 대기 152초가 여유 120초를 넘긴다.
	index, polylineByName := crossingIndex(map[string]int{"access": 1, "transfer": 4})
	walk := func(name, start, end string) otp.Leg {
		return otp.Leg{Mode: "WALK", Polyline: polylineByName[name], Start: start, End: end}
	}
	itineraries, err := planArriveBy(t, &Planner{Crossings: index, CrossingSeconds: 38}, func() []otp.Itinerary {
		return []otp.Itinerary{
			itineraryBetween("2026-10-05T08:10:00+09:00", "2026-10-05T08:52:00+09:00",
				walk("access", "2026-10-05T08:10:00+09:00", "2026-10-05T08:15:00+09:00"),
				ride("402", "2026-10-05T08:15:00+09:00", "2026-10-05T08:25:00+09:00"),
				walk("transfer", "2026-10-05T08:25:00+09:00", "2026-10-05T08:30:00+09:00"),
				ride("740", "2026-10-05T08:32:00+09:00", "2026-10-05T08:52:00+09:00")),
			itineraryBetween("2026-10-05T08:00:00+09:00", "2026-10-05T08:52:00+09:00",
				walk("access", "2026-10-05T08:00:00+09:00", "2026-10-05T08:05:00+09:00"),
				ride("402", "2026-10-05T08:05:00+09:00", "2026-10-05T08:15:00+09:00"),
				walk("transfer", "2026-10-05T08:15:00+09:00", "2026-10-05T08:20:00+09:00"),
				ride("740", "2026-10-05T08:32:00+09:00", "2026-10-05T08:52:00+09:00")),
		}
	})
	if err != nil || len(itineraries) != 1 || itineraries[0].Start != "2026-10-05T07:59:22+09:00" {
		t.Errorf("itineraries = %+v, err = %v, want one starting 2026-10-05T07:59:22+09:00", itineraries, err)
	}
}
