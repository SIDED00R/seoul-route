package route

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// boardAt 은 승강장 stopID 에서 타는 지하철 한 구간짜리 여정이다. 승강장은 경유역 하차 승강장에서 북쪽으로 445m 떨어져 있다.
func boardAt(stopID, start, end string) otp.Itinerary {
	return itineraryBetween(start, end, otp.Leg{Mode: "SUBWAY", Route: "5호선", TransitLeg: true, FromStopID: stopID,
		FromLatitude: 37.557, FromLongitude: 126.9727, Start: start, End: end})
}

// planViaTransfer 는 경유역 승강장 RS_1 에 14:10 에 내려 boardings 중 하나를 타는 경로를 찾는다.
func planViaTransfer(t *testing.T, transfers otp.TransferTimes, stayMinutes int,
	boardings []otp.Itinerary) []otp.Itinerary {
	t.Helper()
	first := otp.Leg{Mode: "SUBWAY", Route: "1호선", TransitLeg: true, ToStopID: "seoul:RS_1", ToLatitude: 37.553,
		ToLongitude: 126.9727, Start: "2026-09-14T14:00:00+09:00", End: "2026-09-14T14:10:00+09:00"}
	planner := &Planner{TransferTimes: transfers,
		OTP: &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
			if request.OriginStop == "" {
				return []otp.Itinerary{itineraryBetween(first.Start, first.End, first)}, nil
			}
			return boardings, nil
		}},
	}
	planner.SetStations([]otp.Station{seoulStation})
	depart := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: yeouido, Destination: gangnam,
		Via:   []Point{{Latitude: 37.55407, Longitude: 126.97070, Name: "서울역", StayMinutes: stayMinutes}},
		Modes: []SegmentMode{ModeSubway, ModeSubway}, Depart: &depart})
	if err != nil {
		t.Fatal(err)
	}
	return itineraries
}

// 경유역에서 갈아타는 데 407초가 걸리면 그 전에 떠나는 열차는 빼고, 탈 열차 앞에 통로 leg 를 붙인다. 머물면 체류가 끝난 뒤
// 걷는다. 시간을 모르는 승강장 짝은 거리로 잰다(445m + 60초 + 120초). 같은 승강장에서 다시 타면 걷지 않는다.
func TestSegmentedViaWaitsForTransfer(t *testing.T) {
	known := otp.TransferTimes{{"RS_1", "RS_5"}: 407}
	cases := []struct {
		name        string
		transfers   otp.TransferTimes
		stayMinutes int
		boardings   []otp.Itinerary
		wantLegs    []string
	}{
		{"without_stay", known, 0, []otp.Itinerary{
			boardAt("seoul:RS_5", "2026-09-14T14:12:30+09:00", "2026-09-14T14:20:00+09:00"),
			boardAt("seoul:RS_5", "2026-09-14T14:17:30+09:00", "2026-09-14T14:25:00+09:00"),
		}, []string{"SUBWAY 14:00:00~14:10:00", "WALK 14:10:00~14:16:47", "SUBWAY 14:17:30~14:25:00"}},
		{"walks_after_stay", known, 5, []otp.Itinerary{
			boardAt("seoul:RS_5", "2026-09-14T14:15:00+09:00", "2026-09-14T14:25:00+09:00"),
			boardAt("seoul:RS_5", "2026-09-14T14:18:00+09:00", "2026-09-14T14:28:00+09:00"),
			boardAt("seoul:RS_5", "2026-09-14T14:22:30+09:00", "2026-09-14T14:32:30+09:00"),
		}, []string{"SUBWAY 14:00:00~14:10:00", "WALK 14:15:00~14:21:47", "SUBWAY 14:22:30~14:32:30"}},
		{"unknown_pair_by_distance", nil, 0, []otp.Itinerary{
			boardAt("seoul:RS_5", "2026-09-14T14:12:00+09:00", "2026-09-14T14:22:00+09:00"),
			boardAt("seoul:RS_5", "2026-09-14T14:46:00+09:00", "2026-09-14T14:56:00+09:00"),
		}, []string{"SUBWAY 14:00:00~14:10:00", "WALK 14:10:00~14:20:24", "SUBWAY 14:46:00~14:56:00"}},
		{"same_platform", known, 0, []otp.Itinerary{
			boardAt("seoul:RS_1", "2026-09-14T14:12:00+09:00", "2026-09-14T14:22:00+09:00"),
		}, []string{"SUBWAY 14:00:00~14:10:00", "SUBWAY 14:12:00~14:22:00"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var legs []string
			for _, itinerary := range planViaTransfer(t, testCase.transfers, testCase.stayMinutes, testCase.boardings) {
				for _, leg := range itinerary.Legs {
					legs = append(legs, leg.Mode+" "+leg.Start[11:19]+"~"+leg.End[11:19])
				}
			}
			if !reflect.DeepEqual(legs, testCase.wantLegs) {
				t.Errorf("legs = %v, want %v", legs, testCase.wantLegs)
			}
		})
	}
}

// 통로 leg 를 끼운 환승은 환승 여유를 따로 싣지 않고, 머문 경유지는 환승으로 세지 않는다.
func TestSegmentedViaPassageMarks(t *testing.T) {
	boardings := []otp.Itinerary{boardAt("seoul:RS_5", "2026-09-14T14:22:30+09:00", "2026-09-14T14:32:30+09:00")}
	cases := []struct {
		name                   string
		stayMinutes, transfers int
		staySeconds            float64
	}{
		{"without_stay", 0, 1, 0},
		{"with_stay", 5, 0, 300},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			itinerary := planViaTransfer(t, otp.TransferTimes{{"RS_1", "RS_5"}: 407}, testCase.stayMinutes, boardings)[0]
			arrived, passage := itinerary.Legs[0], itinerary.Legs[1]
			if !passage.InStation || arrived.ViaTransferSeconds != 0 || arrived.StaySeconds != testCase.staySeconds ||
				itinerary.Transfers != testCase.transfers {
				t.Errorf("InStation = %v, ViaTransferSeconds = %v, StaySeconds = %v, Transfers = %d, want true, 0, %v, %d",
					passage.InStation, arrived.ViaTransferSeconds, arrived.StaySeconds, itinerary.Transfers,
					testCase.staySeconds, testCase.transfers)
			}
		})
	}
}

// passageItinerary 는 08:10 에 내려 passageEnd 까지 통로를 걷고 08:20 에 타는 여정이다.
func passageItinerary(route, passageEnd string) otp.Itinerary {
	return itineraryBetween("2026-10-05T08:00:00+09:00", "2026-10-05T08:40:00+09:00",
		ride(route, "2026-10-05T08:00:00+09:00", "2026-10-05T08:10:00+09:00"),
		otp.Leg{Mode: "WALK", InStation: true, Start: "2026-10-05T08:10:00+09:00", End: passageEnd, DurationSeconds: 570},
		ride("5", "2026-10-05T08:20:00+09:00", "2026-10-05T08:40:00+09:00"))
}

func TestArriveDropsMissedTransfer(t *testing.T) {
	itineraries, err := planArriveBy(t, &Planner{}, func() []otp.Itinerary {
		return []otp.Itinerary{passageItinerary("missed", "2026-10-05T08:20:01+09:00"),
			passageItinerary("made", "2026-10-05T08:20:00+09:00")}
	})
	if err != nil || len(itineraries) != 1 || itineraries[0].Legs[0].Route != "made" {
		t.Errorf("itineraries = %+v, err = %v, want only made", itineraries, err)
	}
}

// 통로 끝에서 탑승까지 30초가 안 되면 끝만 탑승 30초 전으로 당기고 소요는 그대로 둔다.
func TestPlanEndsPassageBeforeBoarding(t *testing.T) {
	cases := []struct{ name, end, want string }{
		{"three_seconds_left", "2026-10-05T08:19:57+09:00", "2026-10-05T08:19:30+09:00"},
		{"one_minute_left", "2026-10-05T08:19:00+09:00", "2026-10-05T08:19:00+09:00"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			itineraries, err := planArriveBy(t, &Planner{}, func() []otp.Itinerary {
				return []otp.Itinerary{passageItinerary("1", testCase.end)}
			})
			if err != nil {
				t.Fatal(err)
			}
			if passage := itineraries[0].Legs[1]; passage.End != testCase.want || passage.DurationSeconds != 570 {
				t.Errorf("End = %s, DurationSeconds = %v, want %s, 570", passage.End, passage.DurationSeconds, testCase.want)
			}
		})
	}
}
