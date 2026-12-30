package route

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// crossingIndex 는 이름마다 다른 위도에서 동쪽으로 약 900m 곧게 가는 경로선을 만들고, 그 선 위에 이름별 수만큼 신호
// 횡단보도를 약 88m 간격으로 둔 색인과 이름별 경로선을 돌려준다. 경로선끼리 약 110m 떨어져 서로의 횡단보도를 세지 않는다.
func crossingIndex(countByName map[string]int) (*crossing.Index, map[string]string) {
	var crosswalks []crossing.Crosswalk
	polylineByName := map[string]string{}
	latitude := 37.51
	for name, count := range countByName {
		polylineByName[name] = geo.EncodePolyline([]geo.Point{
			{Latitude: latitude, Longitude: 127.0}, {Latitude: latitude, Longitude: 127.01}})
		for i := 1; i <= count; i++ {
			crosswalks = append(crosswalks, crosswalkAt(latitude, 127.0+0.001*float64(i)))
		}
		latitude += 0.001
	}
	return indexCrosswalks(crosswalks...), polylineByName
}

// indexCrosswalks 는 crosswalkAt 이 만든 횡단보도마다 가운데를 남북으로 지나는 차도를 놓은 색인이다.
func indexCrosswalks(crosswalks ...crossing.Crosswalk) *crossing.Index {
	var roads []crossing.Segment
	for _, crosswalk := range crosswalks {
		longitude := (crosswalk.Start.Longitude + crosswalk.End.Longitude) / 2
		roads = append(roads, crossing.Segment{{Latitude: crosswalk.Start.Latitude - 0.0002, Longitude: longitude},
			{Latitude: crosswalk.Start.Latitude + 0.0002, Longitude: longitude}})
	}
	return crossing.New(crosswalks, roads)
}

// crosswalkAt 은 동서로 놓인 약 18m 길이의 신호 횡단보도다. 위도와 경도는 그 가운데 점이다.
func crosswalkAt(latitude, longitude float64) crossing.Crosswalk {
	return crossing.Crosswalk{Start: geo.Point{Latitude: latitude, Longitude: longitude - 0.0001},
		End: geo.Point{Latitude: latitude, Longitude: longitude + 0.0001}, Signalized: true}
}

func walkLeg(polyline, start, end string, toLatitude, toLongitude float64) otp.Leg {
	return otp.Leg{Mode: "WALK", Polyline: polyline, Start: start, End: end, DurationSeconds: 300, DistanceMeters: 400,
		ToLatitude: toLatitude, ToLongitude: toLongitude}
}

func bikeLeg(polyline, start, end string) otp.Leg {
	return otp.Leg{Mode: "BICYCLE", Polyline: polyline, Start: start, End: end, DurationSeconds: 1200,
		DistanceMeters: 4000}
}

func TestAddCrossingWaits(t *testing.T) {
	t.Run("slack_covers_wait_adds_wait_without_replan", checkAddCrossingWaitsSlackCoversWaitWithoutReplan)

	t.Run("no_transit_middle_bike_wait_delays_end", checkAddCrossingWaitsNoTransitMiddleBikeWaitDelaysEnd)

	t.Run("in_station_walk_no_wait", checkAddCrossingWaitsInStationWalkNoWait)

	t.Run("walk_bike_walk_waits_accumulate_before_boarding", checkAddCrossingWaitsWalkBikeWalkAccumulate)

	t.Run("bike_wait_alone_accumulates_before_boarding", checkAddCrossingWaitsBikeWaitAloneAccumulates)

	t.Run("crosswalk_without_signal_counted_without_wait", checkAddCrossingWaitsWithoutSignalNoWait)
}

func checkAddCrossingWaitsWithoutSignalNoWait(t *testing.T) {
	withoutSignal := crosswalkAt(37.5, 127.002)
	withoutSignal.Signalized = false
	polyline := geo.EncodePolyline([]geo.Point{{Latitude: 37.5, Longitude: 127.0}, {Latitude: 37.5, Longitude: 127.01}})
	leg := walkLeg(polyline, "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.5, 127.01)
	leg.Steps = []otp.Step{{Direction: "DEPART", DistanceMeters: 880, Latitude: 37.5, Longitude: 127.0}}
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", leg)}, nil
	}}
	index := indexCrosswalks(withoutSignal, crosswalkAt(37.5, 127.005))
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	got := itineraries[0].Legs[0]
	if got.Crossings != 2 || got.CrossingWaitSeconds != 38 || itineraries[0].DurationSeconds != 338 ||
		len(got.Steps) != 3 {
		t.Errorf("Crossings, CrossingWaitSeconds, itinerary duration, steps = %d, %v, %v, %+v, want 2, 38, 338, 3 steps",
			got.Crossings, got.CrossingWaitSeconds, itineraries[0].DurationSeconds, got.Steps)
	}
}

func checkAddCrossingWaitsSlackCoversWaitWithoutReplan(t *testing.T) {
	// 탑승 여유 3분이 앞 도보 대기(2곳 76초)보다 크다. 대중교통 뒤 도보 대기(1곳 38초)만 도착을 늦춘다.
	index, polylineByName := crossingIndex(map[string]int{"a": 2, "b": 1})
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "SUBWAY", TransitLeg: true, Start: "2026-09-14T14:08:00+09:00",
				End: "2026-09-14T14:25:00+09:00"},
			walkLeg(polylineByName["b"], "2026-09-14T14:25:00+09:00", "2026-09-14T14:30:00+09:00", 37.50, 127.03))}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	got := itineraries[0]
	if got.Replanned || got.CrossingWaitSeconds != 114 || got.DurationSeconds != 1914 ||
		got.End != "2026-09-14T14:30:38+09:00" {
		t.Errorf("Replanned, CrossingWaitSeconds, DurationSeconds, End = %v, %v, %v, %s, "+
			"want false, 114, 1914, 2026-09-14T14:30:38+09:00",
			got.Replanned, got.CrossingWaitSeconds, got.DurationSeconds, got.End)
	}
	if got.Legs[0].Crossings != 2 || got.Legs[0].DurationSeconds != 376 || got.Legs[1].Crossings != 0 ||
		got.Legs[2].Crossings != 1 || got.Legs[2].DurationSeconds != 338 {
		t.Errorf("legs = %+v, want crossings 2, 0, 1 and walk durations 376, 338", got.Legs)
	}
}

func checkAddCrossingWaitsNoTransitMiddleBikeWaitDelaysEnd(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"bike": 5})
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			walkLeg("", "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
			bikeLeg(polylineByName["bike"], "2026-09-14T14:05:00+09:00", "2026-09-14T14:25:00+09:00"),
			walkLeg("", "2026-09-14T14:25:00+09:00", "2026-09-14T14:30:00+09:00", 37.50, 127.03))}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	if got := itineraries[0]; got.End != "2026-09-14T14:33:10+09:00" || got.DurationSeconds != 1990 {
		t.Errorf("End, Duration = %s, %v, want 2026-09-14T14:33:10+09:00, 1990", got.End, got.DurationSeconds)
	}
}

func checkAddCrossingWaitsInStationWalkNoWait(t *testing.T) {
	// 역 안 환승 통로는 경로선이 지상 횡단보도 위를 지나도 대기를 더하지 않는다.
	index, polylineByName := crossingIndex(map[string]int{"street": 1, "passage": 2})
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		passage := walkLeg(polylineByName["passage"], "2026-09-14T14:10:00+09:00", "2026-09-14T14:12:00+09:00",
			37.48, 126.98)
		passage.InStation = true
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:40:00+09:00",
			walkLeg(polylineByName["street"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:03:00+09:00",
				37.49, 126.98),
			otp.Leg{Mode: "SUBWAY", Route: "4호선", TransitLeg: true, Start: "2026-09-14T14:05:00+09:00",
				End: "2026-09-14T14:10:00+09:00"},
			passage,
			otp.Leg{Mode: "SUBWAY", Route: "2호선", TransitLeg: true, Start: "2026-09-14T14:20:00+09:00",
				End: "2026-09-14T14:40:00+09:00"})}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	got := itineraries[0]
	if got.Legs[2].Crossings != 0 || got.Legs[2].DurationSeconds != 300 || got.CrossingWaitSeconds != 38 ||
		got.DurationSeconds != 2438 {
		t.Errorf("passage crossings, passage duration, CrossingWaitSeconds, DurationSeconds = %d, %v, %v, %v, "+
			"want 0, 300, 38, 2438",
			got.Legs[2].Crossings, got.Legs[2].DurationSeconds, got.CrossingWaitSeconds, got.DurationSeconds)
	}
}

// 따릉이 접근(도보→자전거→도보) 뒤 버스 탑승. 여유는 1분이고, 재탐색 출발은 마지막 도보 끝(14:07)+누적 대기 114초다.
func newAccessOTP(polylineByName map[string]string) *fakeOTP {
	replanDepart := time.Date(2026, 9, 14, 14, 8, 54, 0, kst)
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:BS_1" && request.Depart != nil && request.Depart.Equal(replanDepart) {
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:08:54+09:00", "2026-09-14T14:40:00+09:00",
				otp.Leg{Mode: "BUS", Route: "472", FromStopID: "seoul:BS_1", TransitLeg: true,
					Start: "2026-09-14T14:15:00+09:00", End: "2026-09-14T14:40:00+09:00"})}, nil
		}
		bike := otp.Leg{Mode: "BICYCLE", Polyline: polylineByName["bike"], Start: "2026-09-14T14:02:00+09:00",
			End: "2026-09-14T14:05:00+09:00", DurationSeconds: 180, ToLatitude: 37.55, ToLongitude: 126.97}
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			walkLeg("", "2026-09-14T14:00:00+09:00", "2026-09-14T14:02:00+09:00", 37.551, 126.971),
			bike,
			walkLeg(polylineByName["w2"], "2026-09-14T14:05:00+09:00", "2026-09-14T14:07:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "BUS", Route: "472", FromStopID: "seoul:BS_1", TransitLeg: true,
				Start: "2026-09-14T14:08:00+09:00", End: "2026-09-14T14:30:00+09:00"})}, nil
	}}
}

func checkAddCrossingWaitsWalkBikeWalkAccumulate(t *testing.T) {
	// 탑승 직전 도보 대기 38초는 여유 60초 안이지만, 탑승 앞 연속 구간 합(76+38=114)으로 판정한다.
	index, polylineByName := crossingIndex(map[string]int{"bike": 2, "w2": 1})
	planner := &Planner{OTP: newAccessOTP(polylineByName), Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	legs := itineraries[0].Legs
	if !itineraries[0].Replanned || len(legs) != 4 || legs[2].Polyline != polylineByName["w2"] ||
		legs[3].Start != "2026-09-14T14:15:00+09:00" {
		t.Errorf("itinerary = %+v, want walk, bike, walk kept and the 14:15 bus swapped in", itineraries[0])
	}
}

func checkAddCrossingWaitsBikeWaitAloneAccumulates(t *testing.T) {
	// 탑승 직전 도보에 횡단보도가 없어도 자전거 3곳 114초가 누적돼 재탐색한다.
	index, polylineByName := crossingIndex(map[string]int{"bike": 3})
	planner := &Planner{OTP: newAccessOTP(polylineByName), Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	if got := itineraries[0]; !got.Replanned || got.Legs[3].Start != "2026-09-14T14:15:00+09:00" {
		t.Errorf("itinerary = %+v, want the 14:15 bus swapped in", got)
	}
}

func TestReplanFrom(t *testing.T) {
	t.Run("missed_boarding_replans_from_walk_end", checkReplanFromMissedBoardingReplansFromWalkEnd)

	t.Run("replan_no_route_keeps_itinerary", checkReplanFromNoRouteKeepsItinerary)

	t.Run("anchored_destination_rail_end_keeps_exit", checkReplanFromAnchoredDestinationRailEndKeepsExit)

	t.Run("anchored_destination_walk_end_no_exit", checkReplanFromAnchoredDestinationWalkEndNoExit)
}

func checkReplanFromMissedBoardingReplansFromWalkEnd(t *testing.T) {
	// 앞 도보 대기 3곳 114초가 탑승 여유 1분을 넘긴다. 도보 끝 14:05 + 114초 = 14:06:54 에 역 A 에서 다시 찾는다.
	index, polylineByName := crossingIndex(map[string]int{"a": 3, "b": 1, "c": 2})
	replanDepart := time.Date(2026, 9, 14, 14, 6, 54, 0, kst)
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:ST_A" && request.Depart != nil && request.Depart.Equal(replanDepart) {
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:06:54+09:00", "2026-09-14T14:40:00+09:00",
				otp.Leg{Mode: "SUBWAY", TransitLeg: true, Start: "2026-09-14T14:12:00+09:00",
					End: "2026-09-14T14:36:00+09:00"},
				walkLeg(polylineByName["c"], "2026-09-14T14:36:00+09:00", "2026-09-14T14:40:00+09:00", 37.50,
					127.03))}, nil
		}
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "SUBWAY", TransitLeg: true, FromStopID: "seoul:ST_A", Start: "2026-09-14T14:06:00+09:00",
				End: "2026-09-14T14:25:00+09:00"},
			walkLeg(polylineByName["b"], "2026-09-14T14:25:00+09:00", "2026-09-14T14:30:00+09:00", 37.50, 127.03))}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	got := itineraries[0]
	if !got.Replanned || len(got.Legs) != 3 || got.Legs[1].Start != "2026-09-14T14:12:00+09:00" ||
		got.Legs[2].Polyline != polylineByName["c"] {
		t.Fatalf("legs = %+v, want the replanned subway and walk c swapped in", got.Legs)
	}
	// 소요 = 14:00 → 14:40 + 뒤 도보 대기 76초. 대기 합 = 앞 도보 114 + 뒤 도보 76
	if got.DurationSeconds != 2476 || got.CrossingWaitSeconds != 190 || got.End != "2026-09-14T14:41:16+09:00" ||
		got.Transfers != 0 {
		t.Errorf("DurationSeconds, CrossingWaitSeconds, End, Transfers = %v, %v, %s, %d, "+
			"want 2476, 190, 2026-09-14T14:41:16+09:00, 0",
			got.DurationSeconds, got.CrossingWaitSeconds, got.End, got.Transfers)
	}
}

func checkReplanFromNoRouteKeepsItinerary(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:ST_A" {
			return nil, otp.ErrNoRoute
		}
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "SUBWAY", TransitLeg: true, FromStopID: "seoul:ST_A", Start: "2026-09-14T14:06:00+09:00",
				End: "2026-09-14T14:30:00+09:00"})}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %d, err = %v, want 1", len(itineraries), err)
	}
	if got := itineraries[0]; got.Replanned || got.CrossingWaitSeconds != 114 || got.DurationSeconds != 1914 {
		t.Errorf("Replanned, CrossingWaitSeconds, DurationSeconds = %v, %v, %v, want false, 114, 1914",
			got.Replanned, got.CrossingWaitSeconds, got.DurationSeconds)
	}
}

// 도착지가 강남역으로 앵커링된 요청. 처음 후보는 1호선을 놓치고 역 A 에서 다시 찾으면 replanned 가 나온다.
func planToGangnamStation(t *testing.T, replanned otp.Itinerary) otp.Itinerary {
	t.Helper()
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:ST_A" {
			return []otp.Itinerary{replanned}, nil
		}
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "SUBWAY", Route: "1호선", FromStopID: "seoul:ST_A", TransitLeg: true,
				Start: "2026-09-14T14:06:00+09:00", End: "2026-09-14T14:30:00+09:00"})}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	planner.SetStations(
		[]otp.Station{{ID: "seoul:ST_강남", Name: "강남", Latitude: gangnam.Latitude, Longitude: gangnam.Longitude}},
	)
	destination := Point{Latitude: gangnam.Latitude, Longitude: gangnam.Longitude, Name: "강남역"}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: destination})
	if err != nil || len(itineraries) == 0 || !itineraries[0].Replanned {
		t.Fatalf("itineraries = %+v, err = %v, want a replanned itinerary", itineraries, err)
	}
	return itineraries[0]
}

func checkReplanFromAnchoredDestinationRailEndKeepsExit(t *testing.T) {
	got := planToGangnamStation(t, itineraryBetween("2026-09-14T14:06:54+09:00", "2026-09-14T14:40:00+09:00",
		otp.Leg{Mode: "SUBWAY", Route: "9호선", FromStopID: "seoul:ST_A", TransitLeg: true,
			Start: "2026-09-14T14:12:00+09:00", End: "2026-09-14T14:40:00+09:00"}))
	if got.End != "2026-09-14T14:41:00+09:00" || got.DurationSeconds != 2460 {
		t.Errorf("End, Duration = %s, %v, want 2026-09-14T14:41:00+09:00, 2460", got.End, got.DurationSeconds)
	}
}

func checkReplanFromAnchoredDestinationWalkEndNoExit(t *testing.T) {
	got := planToGangnamStation(t, itineraryBetween("2026-09-14T14:06:54+09:00", "2026-09-14T14:42:00+09:00",
		otp.Leg{Mode: "BUS", Route: "402", FromStopID: "seoul:ST_A", TransitLeg: true,
			Start: "2026-09-14T14:12:00+09:00", End: "2026-09-14T14:40:00+09:00"},
		walkLeg("", "2026-09-14T14:40:00+09:00", "2026-09-14T14:42:00+09:00", gangnam.Latitude, gangnam.Longitude)))
	if got.End != "2026-09-14T14:42:00+09:00" || got.DurationSeconds != 2520 {
		t.Errorf("End, Duration = %s, %v, want 2026-09-14T14:42:00+09:00, 2520", got.End, got.DurationSeconds)
	}
}

// missedRide 는 14:05 까지 걷고 14:06 에 stop 에서 mode 를 타는 여정이다. 경로선 polyline 의 횡단보도 대기로 이 차를 놓친다.
func missedRide(polyline, mode, stop string) otp.Itinerary {
	end := "2026-09-14T14:30:00+09:00"
	return itineraryBetween("2026-09-14T14:00:00+09:00", end,
		walkLeg(polyline, "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
		otp.Leg{Mode: mode, Route: stop, FromStopID: stop, TransitLeg: true, Start: "2026-09-14T14:06:00+09:00", End: end})
}

// laterRide 는 stop 에서 14:12 에 mode 를 타 14:40 에 닿는 여정이다.
func laterRide(mode, stop string) otp.Itinerary {
	start, end := "2026-09-14T14:12:00+09:00", "2026-09-14T14:40:00+09:00"
	return itineraryBetween(start, end,
		otp.Leg{Mode: mode, Route: stop, FromStopID: stop, TransitLeg: true, Start: start, End: end})
}

func TestReplanMode(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	cases := []struct {
		name    string
		mode    SegmentMode
		vehicle string
	}{
		{"any_bus_only_replans_with_bus", ModeAny, "BUS"},
		{"any_subway_only_replans_with_subway", ModeAny, "SUBWAY"},
		{"locked_bus_replans_with_bus", ModeBus, "BUS"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
				if request.OriginStop == "" {
					return []otp.Itinerary{missedRide(polylineByName["a"], testCase.vehicle, "S1")}, nil
				}
				if len(request.Modes.Transit.Modes) == 1 {
					return []otp.Itinerary{laterRide(request.Modes.Transit.Modes[0].Mode, "S1")}, nil
				}
				return []otp.Itinerary{laterRide("RAIL", "S1")}, nil
			}}
			planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
			got := planCandidates(t, planner,
				PlanRequest{Origin: seoul, Destination: gangnam, Modes: []SegmentMode{testCase.mode}})
			if len(got) != 1 || !got[0].Replanned || got[0].Legs[1].Mode != testCase.vehicle {
				t.Errorf("itineraries = %+v, want one replanned with %s", got, testCase.vehicle)
			}
		})
	}
}

func checkApplyCrossingsEveryMissedReplanned(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop != "" {
			return []otp.Itinerary{laterRide("BUS", request.OriginStop)}, nil
		}
		return []otp.Itinerary{missedRide(polylineByName["a"], "BUS", "S1"), missedRide(polylineByName["a"], "BUS", "S2"),
			missedRide(polylineByName["a"], "BUS", "S3"), missedRide(polylineByName["a"], "BUS", "S4")}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	got := planCandidates(t, planner, PlanRequest{Origin: seoul, Destination: gangnam})
	if len(got) != 4 || !got[0].Replanned || !got[1].Replanned || !got[2].Replanned || !got[3].Replanned {
		t.Errorf("itineraries = %+v, want all four replanned", got)
	}
}

func checkApplyCrossingsSubwayReplanKeptBesideBikeMix(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	bike := bikeLeg("", "2026-09-14T14:00:00+09:00", "2026-09-14T14:03:00+09:00")
	bike.RentedBike = true
	bikeMix := itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00", bike,
		missedRide("", "SUBWAY", "S1").Legs[1])
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop != "" {
			return []otp.Itinerary{laterRide("SUBWAY", "S1")}, nil
		}
		return []otp.Itinerary{bikeMix, missedRide(polylineByName["a"], "SUBWAY", "S1")}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	got := planCandidates(t, planner, PlanRequest{Origin: seoul, Destination: gangnam})
	if len(got) != 2 || got[0].Replanned || !got[1].Replanned {
		t.Errorf("itineraries = %+v, want the bike mix and the subway replan", got)
	}
}

func TestApplyCrossings(t *testing.T) {
	t.Run("every_missed_candidate_replanned", checkApplyCrossingsEveryMissedReplanned)

	t.Run("subway_replan_kept_beside_bike_mix", checkApplyCrossingsSubwayReplanKeptBesideBikeMix)

	t.Run("replan_same_transit_as_kept_candidate_dropped", checkApplyCrossingsReplanSameTransitAsKeptDropped)

	t.Run("via_request_not_replanned", checkApplyCrossingsViaRequestNotReplanned)

	t.Run("replans_same_transit_and_direction_keep_best_score", checkApplyCrossingsSameTransitAndDirectionKeepBest)

	t.Run("replans_opposite_directions_both_kept", checkApplyCrossingsOppositeDirectionsBothKept)

	t.Run("replan_same_transit_as_missed_unreplanned_kept", checkApplyCrossingsSameTransitAsMissedUnreplannedKept)

	t.Run("missed_first_boarding_departs_earlier", checkApplyCrossingsMissedFirstBoardingDepartsEarlier)

	t.Run("departing_earlier_before_request_time_replans", checkApplyCrossingsBeforeRequestTimeReplans)

	t.Run("missed_transfer_replans_without_departing_earlier", checkApplyCrossingsMissedTransferReplans)

	t.Run("missed_transfer_after_departing_earlier_replans", checkApplyCrossingsTransferAfterDepartingEarlier)

	t.Run("replan_earlier_train_than_kept_candidate_kept", checkApplyCrossingsEarlierTrainThanKeptKept)

	t.Run("replan_same_train_as_kept_candidate_dropped", checkApplyCrossingsSameTrainAsKeptDropped)

	t.Run("replan_later_train_with_other_next_stop_dropped", checkApplyCrossingsLaterTrainOtherNextStopDropped)

	t.Run("depart_now_departing_earlier_shortens_depart_in", checkApplyCrossingsDepartNowShortensDepartIn)
}

// newMissedBusPlanner 는 08:41 에 나서 6분 걷고 30초 뒤 470 을 타는 후보를 찾는다. 걷는 동안 횡단보도 대기가 114초(3곳)
// 있고, 정류장에서 다시 찾으면 750 이 나온다.
func newMissedBusPlanner() *Planner {
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:BS_1" {
			return []otp.Itinerary{itineraryBetween("2026-10-05T08:50:00+09:00", "2026-10-05T09:20:00+09:00",
				ride("750", "2026-10-05T08:50:00+09:00", "2026-10-05T09:20:00+09:00"))}, nil
		}
		bus := ride("470", "2026-10-05T08:47:30+09:00", "2026-10-05T09:10:00+09:00")
		bus.FromStopID = "seoul:BS_1"
		return []otp.Itinerary{itineraryBetween("2026-10-05T08:41:00+09:00", "2026-10-05T09:10:00+09:00",
			walkLeg(polylineByName["a"], "2026-10-05T08:41:00+09:00", "2026-10-05T08:47:00+09:00", 37.55, 126.97), bus)}, nil
	}}
	return &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
}

// planMissedBus 는 newMissedBusPlanner 로 depart 출발을 찾는다. departNow 면 depart 를 현재 시각으로 두고 "지금 출발"로 찾는다.
func planMissedBus(t *testing.T, depart string, departNow bool) otp.Itinerary {
	t.Helper()
	departAt, err := time.Parse(time.RFC3339, depart)
	if err != nil {
		t.Fatal(err)
	}
	planner := newMissedBusPlanner()
	planner.Now = func() time.Time { return departAt }
	request := PlanRequest{Origin: seoul, Destination: gangnam}
	if !departNow {
		request.Depart = &departAt
	}
	itineraries, err := planner.Plan(context.Background(), request)
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %+v, err = %v, want one", itineraries, err)
	}
	return itineraries[0]
}

func checkApplyCrossingsMissedFirstBoardingDepartsEarlier(t *testing.T) {
	got := planMissedBus(t, "2026-10-05T08:39:36+09:00", false)
	if got.Replanned || got.Start != "2026-10-05T08:39:36+09:00" || got.Legs[0].Start != got.Start ||
		got.Legs[0].End != "2026-10-05T08:45:36+09:00" || got.Legs[1].Start != "2026-10-05T08:47:30+09:00" {
		t.Errorf("itinerary = %+v, want 470 with walk 08:39:36~08:45:36", got)
	}
}

func checkApplyCrossingsBeforeRequestTimeReplans(t *testing.T) {
	got := planMissedBus(t, "2026-10-05T08:39:37+09:00", false)
	if !got.Replanned || got.Start != "2026-10-05T08:41:00+09:00" || got.Legs[1].Route != "750" {
		t.Errorf("itinerary = %+v, want replanned 750 starting 08:41", got)
	}
}

func checkApplyCrossingsDepartNowShortensDepartIn(t *testing.T) {
	// 08:41 출발이 84초 당겨져 08:39:36 이 된다. 08:30 부터 576초.
	got := planMissedBus(t, "2026-10-05T08:30:00+09:00", true)
	if got.Start != "2026-10-05T08:39:36+09:00" || got.DepartInSeconds != 576 {
		t.Errorf("Start, DepartInSeconds = %s, %v, want 2026-10-05T08:39:36+09:00, 576", got.Start, got.DepartInSeconds)
	}
}

func checkApplyCrossingsTransferAfterDepartingEarlier(t *testing.T) {
	// 첫 탑승은 38초 일찍 나서면 타지만, 환승 도보 대기 152초(4곳)가 환승 여유 120초를 넘는다.
	index, polylineByName := crossingIndex(map[string]int{"access": 1, "transfer": 4})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:BS_2" {
			return []otp.Itinerary{itineraryBetween("2026-10-05T09:02:32+09:00", "2026-10-05T09:32:00+09:00",
				ride("750", "2026-10-05T09:12:00+09:00", "2026-10-05T09:32:00+09:00"))}, nil
		}
		transfer := ride("740", "2026-10-05T09:02:00+09:00", "2026-10-05T09:22:00+09:00")
		transfer.FromStopID = "seoul:BS_2"
		return []otp.Itinerary{itineraryBetween("2026-10-05T08:40:00+09:00", "2026-10-05T09:22:00+09:00",
			walkLeg(polylineByName["access"], "2026-10-05T08:40:00+09:00", "2026-10-05T08:45:00+09:00", 37.55, 126.97),
			ride("402", "2026-10-05T08:45:00+09:00", "2026-10-05T08:55:00+09:00"),
			walkLeg(polylineByName["transfer"], "2026-10-05T08:55:00+09:00", "2026-10-05T09:00:00+09:00", 37.55, 126.97),
			transfer)}, nil
	}}
	depart := time.Date(2026, 10, 5, 8, 30, 0, 0, kst)
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam, Depart: &depart})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %+v, err = %v, want one", itineraries, err)
	}
	if got := itineraries[0]; !got.Replanned || got.Start != "2026-10-05T08:39:22+09:00" || got.Legs[3].Route != "750" ||
		got.CrossingWaitSeconds != 190 {
		t.Errorf("itinerary = %+v, want replanned 750 transfer starting 08:39:22 with 190s of waits", got)
	}
}

// planTwoWaysToLine2 는 08:30 출발로 찾는다. 걷는 후보는 38초 일찍 나서 09:02 2호선을 타고 09:30:55 에 도착하고,
// 걷다가 자전거를 타는 후보는 09:12 2호선으로 09:40:55 에 도착한다. 자전거만 타는 후보는 일찍 나설 수 없어 다시 찾은 2호선(다음
// 정차 nextStop, start~end)을 탄다.
func planTwoWaysToLine2(t *testing.T, nextStop, start, end string) []otp.Itinerary {
	t.Helper()
	index, polylineByName := crossingIndex(map[string]int{"walk": 1, "bike": 1})
	line2 := func(nextStop, start, end string) otp.Leg {
		return otp.Leg{Mode: "SUBWAY", Route: "2호선", FromStopID: "seoul:ST_A", NextStop: nextStop, TransitLeg: true,
			Start: start, End: end}
	}
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:ST_A" {
			return []otp.Itinerary{itineraryBetween("2026-10-05T08:46:38+09:00", end, line2(nextStop, start, end))}, nil
		}
		return []otp.Itinerary{
			itineraryBetween("2026-10-05T08:31:00+09:00", "2026-10-05T09:30:55+09:00",
				walkLeg(polylineByName["walk"], "2026-10-05T08:31:00+09:00", "2026-10-05T09:02:00+09:00", 37.55, 126.97),
				line2("을지로입구(2호선)", "2026-10-05T09:02:00+09:00", "2026-10-05T09:30:55+09:00")),
			itineraryBetween("2026-10-05T08:41:00+09:00", "2026-10-05T09:40:55+09:00",
				walkLeg("", "2026-10-05T08:41:00+09:00", "2026-10-05T08:52:00+09:00", 37.551, 126.971),
				bikeLeg("", "2026-10-05T08:52:00+09:00", "2026-10-05T09:12:00+09:00"),
				line2("을지로입구(2호선)", "2026-10-05T09:12:00+09:00", "2026-10-05T09:40:55+09:00")),
			itineraryBetween("2026-10-05T08:30:10+09:00", "2026-10-05T09:15:00+09:00",
				bikeLeg(polylineByName["bike"], "2026-10-05T08:30:10+09:00", "2026-10-05T08:46:00+09:00"),
				line2("을지로입구(2호선)", "2026-10-05T08:46:00+09:00", "2026-10-05T09:15:00+09:00")),
		}, nil
	}}
	depart := time.Date(2026, 10, 5, 8, 30, 0, 0, kst)
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	return planCandidates(t, planner, PlanRequest{Origin: seoul, Destination: gangnam, Depart: &depart})
}

func checkApplyCrossingsEarlierTrainThanKeptKept(t *testing.T) {
	got := planTwoWaysToLine2(t, "을지로입구(2호선)", "2026-10-05T08:50:30+09:00", "2026-10-05T09:19:25+09:00")
	if len(got) != 3 || !got[0].Replanned || got[0].End != "2026-10-05T09:19:25+09:00" {
		t.Errorf("itineraries = %+v, want the replan arriving 09:19:25 first and the two kept candidates", got)
	}
}

func checkApplyCrossingsSameTrainAsKeptDropped(t *testing.T) {
	got := planTwoWaysToLine2(t, "을지로입구(2호선)", "2026-10-05T09:02:00+09:00", "2026-10-05T09:30:55+09:00")
	if len(got) != 2 || got[0].Replanned || got[1].Replanned {
		t.Errorf("itineraries = %+v, want only the two kept candidates", got)
	}
}

func checkApplyCrossingsLaterTrainOtherNextStopDropped(t *testing.T) {
	// 급행처럼 다음 정차역만 다르고 더 늦게 도착하는 재탐색 후보도 열등 복제다.
	got := planTwoWaysToLine2(t, "시청(2호선)", "2026-10-05T09:04:40+09:00", "2026-10-05T09:32:25+09:00")
	if len(got) != 2 || got[0].Replanned || got[1].Replanned {
		t.Errorf("itineraries = %+v, want only the two kept candidates", got)
	}
}

func checkApplyCrossingsMissedTransferReplans(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:BS_2" {
			return []otp.Itinerary{itineraryBetween("2026-10-05T09:05:00+09:00", "2026-10-05T09:30:00+09:00",
				ride("750", "2026-10-05T09:05:00+09:00", "2026-10-05T09:30:00+09:00"))}, nil
		}
		transfer := ride("470", "2026-10-05T09:00:00+09:00", "2026-10-05T09:20:00+09:00")
		transfer.FromStopID = "seoul:BS_2"
		return []otp.Itinerary{itineraryBetween("2026-10-05T08:41:00+09:00", "2026-10-05T09:20:00+09:00",
			ride("402", "2026-10-05T08:41:00+09:00", "2026-10-05T08:54:00+09:00"),
			walkLeg(polylineByName["a"], "2026-10-05T08:54:00+09:00", "2026-10-05T09:00:00+09:00", 37.55, 126.97),
			transfer)}, nil
	}}
	depart := time.Date(2026, 10, 5, 8, 30, 0, 0, time.FixedZone("KST", 9*3600))
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(),
		PlanRequest{Origin: seoul, Destination: gangnam, Depart: &depart})
	if err != nil || len(itineraries) != 1 || !itineraries[0].Replanned ||
		itineraries[0].Start != "2026-10-05T08:41:00+09:00" || itineraries[0].Legs[2].Route != "750" {
		t.Errorf("itineraries = %+v, err = %v, want replanned 750 transfer starting 08:41", itineraries, err)
	}
}

func checkApplyCrossingsReplanSameTransitAsKeptDropped(t *testing.T) {
	// 버스 정류장에서 다시 찾은 결과가 놓치지 않은 후보와 같은 2호선(같은 탑승역)이면 열등 복제다.
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.OriginStop == "seoul:BS_1" {
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:06:54+09:00", "2026-09-14T14:40:00+09:00",
				walkLeg("", "2026-09-14T14:06:54+09:00", "2026-09-14T14:09:00+09:00", 37.55, 126.97),
				otp.Leg{Mode: "SUBWAY", Route: "2호선", FromStopID: "seoul:ST_A", TransitLeg: true,
					Start: "2026-09-14T14:12:00+09:00", End: "2026-09-14T14:40:00+09:00"})}, nil
		}
		return []otp.Itinerary{
			itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
				otp.Leg{Mode: "SUBWAY", Route: "2호선", FromStopID: "seoul:ST_A", TransitLeg: true,
					Start: "2026-09-14T14:00:00+09:00", End: "2026-09-14T14:30:00+09:00"}),
			itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:35:00+09:00",
				walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55,
					126.97),
				otp.Leg{Mode: "BUS", Route: "472", FromStopID: "seoul:BS_1", TransitLeg: true,
					Start: "2026-09-14T14:06:00+09:00", End: "2026-09-14T14:35:00+09:00"}),
		}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 || itineraries[0].Replanned || itineraries[0].Legs[0].Route != "2호선" {
		t.Errorf("itineraries = %+v, err = %v, want only the direct 2호선", itineraries, err)
	}
}

func checkApplyCrossingsViaRequestNotReplanned(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	fake := &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "SUBWAY", TransitLeg: true, FromStopID: "seoul:ST_A", Start: "2026-09-14T14:06:00+09:00",
				End: "2026-09-14T14:30:00+09:00"})}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam,
		Via: []Point{{Latitude: 37.52, Longitude: 126.92}}})
	if err != nil || len(itineraries) == 0 {
		t.Fatalf("itineraries = %d, err = %v, want some", len(itineraries), err)
	}
	if got := itineraries[0]; got.Replanned || got.CrossingWaitSeconds != 114 || got.DurationSeconds != 1914 {
		t.Errorf("Replanned, CrossingWaitSeconds, DurationSeconds = %v, %v, %v, want false, 114, 1914",
			got.Replanned, got.CrossingWaitSeconds, got.DurationSeconds)
	}
}

// 버스 472(정류장 1)·6516(정류장 2) 후보가 둘 다 탑승을 놓쳐 같은 역의 2호선으로 다시 찾아진다.
func newTwoReplannedOTP(polylineByName map[string]string, nextStopFromStop1, nextStopFromStop2 string) *fakeOTP {
	return &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		switch request.OriginStop {
		case "seoul:BS_1":
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:06:54+09:00", "2026-09-14T14:40:00+09:00",
				walkLeg("", "2026-09-14T14:06:54+09:00", "2026-09-14T14:10:00+09:00", 37.56, 126.98),
				otp.Leg{Mode: "SUBWAY", Route: "2호선", FromStopID: "seoul:ST_X", TransitLeg: true,
					NextStop: nextStopFromStop1, Start: "2026-09-14T14:12:00+09:00", End: "2026-09-14T14:40:00+09:00"})}, nil
		case "seoul:BS_2":
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:09:54+09:00", "2026-09-14T14:45:00+09:00",
				walkLeg("", "2026-09-14T14:09:54+09:00", "2026-09-14T14:14:00+09:00", 37.56, 126.98),
				otp.Leg{Mode: "SUBWAY", Route: "2호선", FromStopID: "seoul:ST_X", TransitLeg: true,
					NextStop: nextStopFromStop2, Start: "2026-09-14T14:17:00+09:00", End: "2026-09-14T14:45:00+09:00"})}, nil
		}
		return []otp.Itinerary{
			itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:35:00+09:00",
				walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55,
					126.97),
				otp.Leg{Mode: "BUS", Route: "472", FromStopID: "seoul:BS_1", TransitLeg: true,
					Start: "2026-09-14T14:06:00+09:00", End: "2026-09-14T14:35:00+09:00"}),
			itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:38:00+09:00",
				walkLeg(polylineByName["b"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:08:00+09:00", 37.56,
					126.96),
				otp.Leg{Mode: "BUS", Route: "6516", FromStopID: "seoul:BS_2", TransitLeg: true,
					Start: "2026-09-14T14:09:00+09:00", End: "2026-09-14T14:38:00+09:00"}),
		}, nil
	}}
}

func checkApplyCrossingsSameTransitAndDirectionKeepBest(t *testing.T) {
	index, polylineByName := crossingIndex(map[string]int{"a": 3, "b": 3})
	planner := &Planner{OTP: newTwoReplannedOTP(polylineByName, "을지로입구(2호선)", "을지로입구(2호선)"),
		Crossings: index, CrossingSeconds: 38}
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: seoul, Destination: gangnam})
	if err != nil || len(itineraries) != 1 {
		t.Fatalf("itineraries = %+v, err = %v, want 1", itineraries, err)
	}
	if got := itineraries[0]; !got.Replanned || got.Legs[0].Polyline != polylineByName["a"] ||
		got.End != "2026-09-14T14:40:00+09:00" {
		t.Errorf("itinerary = %+v, want the 472 replan arriving 2026-09-14T14:40:00+09:00", got)
	}
}

func checkApplyCrossingsOppositeDirectionsBothKept(t *testing.T) {
	// 같은 역·같은 2호선이라도 다음 정차역이 다르면 순환선 내선·외선이라 둘 다 남긴다.
	index, polylineByName := crossingIndex(map[string]int{"a": 3, "b": 3})
	planner := &Planner{OTP: newTwoReplannedOTP(polylineByName, "을지로입구(2호선)", "충정로(2호선)"),
		Crossings: index, CrossingSeconds: 38}
	itineraries := planCandidates(t, planner, PlanRequest{Origin: seoul, Destination: gangnam})
	if len(itineraries) != 2 || !itineraries[0].Replanned || !itineraries[1].Replanned {
		t.Errorf("itineraries = %+v, want both replans", itineraries)
	}
}

func checkApplyCrossingsSameTransitAsMissedUnreplannedKept(t *testing.T) {
	// 놓친 후보 넷 중 넷째(472, 다음 정차 Y)는 다시 찾은 경로가 없어 놓친 채 남는다. 도착이 더 일러도 탈 수 없는 차라 같은 472
	// 재탐색을 지우지 않는다.
	index, polylineByName := crossingIndex(map[string]int{"a": 3})
	first := func(route, stop, next, end string) otp.Itinerary {
		return itineraryBetween("2026-09-14T14:00:00+09:00", end,
			walkLeg(polylineByName["a"], "2026-09-14T14:00:00+09:00", "2026-09-14T14:05:00+09:00", 37.55, 126.97),
			otp.Leg{Mode: "BUS", Route: route, FromStopID: stop, FromName: stop, ToName: next, NextStop: next,
				TransitLeg: true, Start: "2026-09-14T14:06:00+09:00", End: end})
	}
	routeByStop := map[string]string{"seoul:BS_1": "472", "seoul:BS_2": "100", "seoul:BS_3": "200"}
	fake := &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
		if request.Origin.Latitude == 37.56 {
			return nil, otp.ErrNoRoute
		}
		if request.Depart != nil && request.OriginStop != "" {
			return []otp.Itinerary{itineraryBetween("2026-09-14T14:06:54+09:00", "2026-09-14T14:40:00+09:00",
				otp.Leg{Mode: "BUS", Route: routeByStop[request.OriginStop], FromStopID: request.OriginStop,
					FromName: request.OriginStop, ToName: "X", NextStop: "X", TransitLeg: true,
					Start: "2026-09-14T14:12:00+09:00", End: "2026-09-14T14:40:00+09:00"})}, nil
		}
		unreplannable := first("472", "seoul:BS_1", "Y", "2026-09-14T14:36:00+09:00")
		unreplannable.Legs[0].ToLatitude = 37.56
		return []otp.Itinerary{
			first("472", "seoul:BS_1", "X", "2026-09-14T14:30:00+09:00"),
			first("100", "seoul:BS_2", "X", "2026-09-14T14:32:00+09:00"),
			first("200", "seoul:BS_3", "X", "2026-09-14T14:34:00+09:00"),
			unreplannable,
		}, nil
	}}
	planner := &Planner{OTP: fake, Crossings: index, CrossingSeconds: 38}
	itineraries := planCandidates(t, planner, PlanRequest{Origin: seoul, Destination: gangnam})
	if len(itineraries) != 4 || itineraries[0].Replanned || itineraries[0].Legs[1].Route != "472" ||
		!itineraries[1].Replanned || itineraries[1].Legs[1].Route != "472" {
		t.Errorf("itineraries = %+v, want the missed 472 first and the replanned 472 next", itineraries)
	}
}
