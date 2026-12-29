package route

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 종로3가 1호선에서 5호선으로 갈아타는 데 407초가 걸린다. 다음 구간의 첫 열차(하차 150초 뒤)는 못 타고, 둘째 열차 앞에
// 통로 leg 가 붙는다.
func TestSegmentedViaWaitsForTransfer(t *testing.T) {
	line1 := otp.Leg{Mode: "SUBWAY", Route: "1호선", TransitLeg: true, ToName: "종로3가(1호선)", ToStopID: "seoul:RS_1",
		Start: "2026-09-14T14:00:00+09:00", End: "2026-09-14T14:10:00+09:00"}
	line5 := func(start, end string) otp.Itinerary {
		return itineraryBetween(start, end, otp.Leg{Mode: "SUBWAY", Route: "5호선", TransitLeg: true,
			FromName: "종로3가(5호선)", FromStopID: "seoul:RS_5", Start: start, End: end})
	}
	planner := &Planner{
		TransferTimes: otp.TransferTimes{{"RS_1", "RS_5"}: 407},
		OTP: &fakeOTP{answer: func(request otp.Request) ([]otp.Itinerary, error) {
			if request.OriginStop == "" {
				return []otp.Itinerary{itineraryBetween(line1.Start, line1.End, line1)}, nil
			}
			return []otp.Itinerary{line5("2026-09-14T14:12:30+09:00", "2026-09-14T14:20:00+09:00"),
				line5("2026-09-14T14:17:30+09:00", "2026-09-14T14:25:00+09:00")}, nil
		}},
	}
	planner.SetStations([]otp.Station{seoulStation})
	depart := time.Date(2026, 9, 14, 14, 0, 0, 0, kst)
	itineraries, err := planner.Plan(context.Background(), PlanRequest{Origin: yeouido, Destination: gangnam,
		Via:   []Point{{Latitude: 37.55407, Longitude: 126.97070, Name: "서울역"}},
		Modes: []SegmentMode{ModeSubway, ModeSubway}, Depart: &depart})
	if err != nil {
		t.Fatal(err)
	}
	if len(itineraries) != 1 || len(itineraries[0].Legs) != 3 {
		t.Fatalf("itineraries = %+v, want one with a passage between two trains", itineraries)
	}
	legs := itineraries[0].Legs
	if passage := legs[1]; !passage.InStation || passage.DurationSeconds != 407 || passage.FromName != "종로3가(1호선)" ||
		passage.ToName != "종로3가(5호선)" || legs[0].ViaTransferSeconds != 0 ||
		legs[2].Start != "2026-09-14T14:17:30+09:00" || itineraries[0].Transfers != 1 {
		t.Errorf("itinerary = %+v, want 407s passage then the 14:17:30 train", itineraries[0])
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
