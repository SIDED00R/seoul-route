package otp

import (
	"reflect"
	"testing"
)

// 도보 leg 양끝이 같은 부모역의 정류장이고 steps 에 역 출입구(EXIT_STATION/ENTER_STATION)가 없으면 InStation(역 안 환승
// 통로). 부모역이 다르거나, 한쪽이 좌표(정류장 없음)거나, 대중교통 leg 거나, 같은 부모역이라도 출입구로 나갔다 들어오는
// 도보(신촌 2호선↔경의중앙선)면 false.
var inStationCases = []struct {
	name string
	leg  string
	want bool
}{
	{"walk_from_coordinate_not_in_station", `{"mode":"WALK","from":{"name":"Origin"},"to":{"name":"사당(4호선)",
	   "stop":{"gtfsId":"seoul:RS_ACC1_S-1-0433","parentStation":{"gtfsId":"seoul:ST_사당"}}}}`, false},
	{"transit_leg_not_in_station", `{"mode":"SUBWAY","transitLeg":true,
	   "from":{"name":"사당(4호선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0433","parentStation":{"gtfsId":"seoul:ST_사당"}}},
	   "to":{"name":"사당(4호선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0433","parentStation":{"gtfsId":"seoul:ST_사당"}}}}`,
		false},
	{"walk_between_platforms_of_same_station_in_station", `{"mode":"WALK","steps":[{"relativeDirection":"DEPART"}],
	   "from":{"name":"사당(4호선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0433","parentStation":{"gtfsId":"seoul:ST_사당"}}},
	   "to":{"name":"사당(2호선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0226","parentStation":{"gtfsId":"seoul:ST_사당"}}}}`,
		true},
	{"walk_between_different_stations_not_in_station", `{"mode":"WALK",
	   "from":{"name":"낙성대","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0227","parentStation":{"gtfsId":"seoul:ST_낙성대"}}},
	   "to":{"name":"사당(2호선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0226","parentStation":{"gtfsId":"seoul:ST_사당"}}}}`,
		false},
	{"walk_between_stops_without_parent_not_in_station", `{"mode":"WALK",
	   "from":{"name":"정류장A","stop":{"gtfsId":"seoul:BS_1"}},"to":{"name":"정류장B","stop":{"gtfsId":"seoul:BS_2"}}}`,
		false},
	{"walk_out_exit_and_back_in_not_in_station", `{"mode":"WALK","steps":[{"relativeDirection":"DEPART"},
	   {"relativeDirection":"EXIT_STATION"},{"relativeDirection":"HARD_RIGHT"},{"relativeDirection":"RIGHT"},
	   {"relativeDirection":"ENTER_STATION"},{"relativeDirection":"LEFT"}],
	   "from":{"name":"신촌(2호선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0240","parentStation":{"gtfsId":"seoul:ST_신촌"}}},
	   "to":{"name":"신촌(경의중앙선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-1252","parentStation":{"gtfsId":"seoul:ST_신촌"}}}}`,
		false},
	{"walk_through_entrance_not_in_station", `{"mode":"WALK",
	   "steps":[{"relativeDirection":"DEPART"},{"relativeDirection":"ENTER_STATION"}],
	   "from":{"name":"신촌(경의중앙선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-1252","parentStation":{"gtfsId":"seoul:ST_신촌"}}},
	   "to":{"name":"신촌(2호선)","stop":{"gtfsId":"seoul:RS_ACC1_S-1-0240","parentStation":{"gtfsId":"seoul:ST_신촌"}}}}`,
		false},
}

// 안내(내비게이션)용 leg 상세: 도보 steps(방향·거리·도로명·역 출입구), 대중교통 중간 정차(이름·좌표·leg 출발 기준 초).
func planDetailItinerary(t *testing.T) Itinerary {
	return planItinerary(t, `{"start":"2026-09-18T09:00:00+09:00","end":"2026-09-18T09:30:00+09:00","legs":[
	 {"mode":"WALK","start":{"scheduledTime":"2026-09-18T09:00:00+09:00"},
	  "end":{"scheduledTime":"2026-09-18T09:05:00+09:00"},
	  "from":{"name":"Origin"},"to":{"name":"강남(2호선)"},
	  "steps":[{"relativeDirection":"DEPART","absoluteDirection":"EAST","streetName":"테헤란로",
	            "distance":120.4,"lat":37.5,"lon":127.0},
	           {"relativeDirection":"RIGHT","absoluteDirection":"SOUTH","streetName":"sidewalk","bogusName":true,
	            "distance":50.2,"lat":37.501,"lon":127.0},
	           {"relativeDirection":"ENTER_STATION","absoluteDirection":"SOUTHEAST","streetName":"강남 8번 출구",
	            "distance":0,"lat":37.5011,"lon":127.0006,"feature":{"name":"강남 8번 출구"}}]},
	 {"mode":"SUBWAY","transitLeg":true,"headsign":"성수",
	  "start":{"scheduledTime":"2026-09-18T09:06:00+09:00"},
	  "end":{"scheduledTime":"2026-09-18T09:20:00+09:00"},
	  "from":{"name":"강남(2호선)"},"to":{"name":"성수"},
	  "intermediatePlaces":[{"name":"역삼","lat":37.5,"lon":127.03,"stop":{"gtfsId":"seoul:RS_1"},
	                         "arrival":{"scheduledTime":"2026-09-18T09:08:00+09:00"}},
	                        {"name":"선릉","lat":37.504,"lon":127.048,"stop":{"gtfsId":"seoul:RS_2"},
	                         "arrival":{"scheduledTime":"2026-09-18T09:10:00+09:00"}}]},
	 {"mode":"BUS","transitLeg":true,"headsign":"서울역",
	  "start":{"scheduledTime":"2026-09-18T09:21:00+09:00"},
	  "end":{"scheduledTime":"2026-09-18T09:29:00+09:00"},
	  "from":{"name":"정류장A"},"to":{"name":"정류장B"}}
	]}`)
}

func TestItinerary(t *testing.T) {
	for _, testCase := range inStationCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := planItinerary(t, `{"legs":[`+testCase.leg+`]}`).Legs[0].InStation; got != testCase.want {
				t.Errorf("InStation = %v, want %v", got, testCase.want)
			}
		})
	}

	detail := planDetailItinerary(t)
	t.Run("walk_steps_drop_bogus_street_and_keep_entrance", func(t *testing.T) {
		checkItineraryWalkStepsDropBogusStreetAndKeepEntrance(t, detail)
	})
	t.Run("transit_stops_offset_from_leg_start", func(t *testing.T) {
		checkItineraryTransitStopsOffsetFromLegStart(t, detail)
	})
	t.Run("next_stop_is_first_intermediate_stop", func(t *testing.T) {
		checkItineraryNextStopIsFirstIntermediateStop(t, detail)
	})
	t.Run("transit_without_intermediate_stops_next_stop_is_destination", func(t *testing.T) {
		checkItineraryTransitWithoutIntermediateStopsNextStopIsDestination(t, detail)
	})
}

func checkItineraryWalkStepsDropBogusStreetAndKeepEntrance(t *testing.T, detail Itinerary) {
	want := []Step{
		{
			Direction:         "DEPART",
			AbsoluteDirection: "EAST",
			Street:            "테헤란로",
			DistanceMeters:    120.4,
			Latitude:          37.5,
			Longitude:         127.0,
		},
		// bogusName 인 생성 이름은 버린다
		{Direction: "RIGHT", AbsoluteDirection: "SOUTH", DistanceMeters: 50.2, Latitude: 37.501, Longitude: 127.0},
		{
			Direction:         "ENTER_STATION",
			AbsoluteDirection: "SOUTHEAST",
			Street:            "강남 8번 출구",
			Latitude:          37.5011,
			Longitude:         127.0006,
			Entrance:          "강남 8번 출구",
		},
	}
	if got := detail.Legs[0].Steps; !reflect.DeepEqual(got, want) {
		t.Errorf("Steps = %+v, want %+v", got, want)
	}
}

// OffsetSeconds 는 leg 출발(09:06) 기준. 09:08 → 120, 09:10 → 240.
func checkItineraryTransitStopsOffsetFromLegStart(t *testing.T, detail Itinerary) {
	want := []Stop{{Name: "역삼", Latitude: 37.5, Longitude: 127.03, StopID: "seoul:RS_1", OffsetSeconds: 120},
		{Name: "선릉", Latitude: 37.504, Longitude: 127.048, StopID: "seoul:RS_2", OffsetSeconds: 240}}
	if got := detail.Legs[1].Stops; !reflect.DeepEqual(got, want) {
		t.Errorf("Stops = %+v, want %+v", got, want)
	}
}

func checkItineraryNextStopIsFirstIntermediateStop(t *testing.T, detail Itinerary) {
	if got := detail.Legs[1].NextStop; got != "역삼" {
		t.Errorf("NextStop = %q, want 역삼", got)
	}
}

func checkItineraryTransitWithoutIntermediateStopsNextStopIsDestination(t *testing.T, detail Itinerary) {
	if got := detail.Legs[2].NextStop; got != "정류장B" {
		t.Errorf("NextStop = %q, want 정류장B", got)
	}
}

// 앞뒤 차는 leg 출발 ±3시간 안·같은 시각 제외(배차 기반 trip 의 막차 sentinel 01:01 제거), 그리고 소요시간이
// 현재 leg 의 0.5~2배인 것만.
func TestNearbyDepartures(t *testing.T) {
	t.Run("keeps_departures_within_three_hours_and_similar_duration", func(t *testing.T) {
		itinerary := planItinerary(t,
			`{"legs":[{"mode":"SUBWAY","transitLeg":true,"route":{"shortName":"4호선","gtfsId":"seoul:RR_4"},
		 "duration":540,"start":{"scheduledTime":"2026-09-14T14:00:00+09:00"},"nextLegs":[
		 {"start":{"scheduledTime":"2026-09-14T14:05:00+09:00"},"duration":540},
		 {"start":{"scheduledTime":"2026-09-14T14:03:00+09:00"},"duration":4860},
		 {"start":{"scheduledTime":"2026-09-14T14:07:00+09:00"},"duration":330},
		 {"start":{"scheduledTime":"2026-09-15T01:01:00+09:00"},"duration":540},
		 {"start":{"scheduledTime":"2026-09-14T14:00:00+09:00"},"duration":540},
		 {"start":{"scheduledTime":"bad"},"duration":540}]}]}`)
		// 14:03 은 반대 방향(한 바퀴), 14:07 은 1호선 계열 노선처럼 조금 다른 소요라 유지, 01:01 은 막차 sentinel, 14:00 은 자기 자신.
		want := []string{"2026-09-14T14:05:00+09:00", "2026-09-14T14:07:00+09:00"}
		if got := itinerary.Legs[0].NextDepartures; !reflect.DeepEqual(got, want) {
			t.Fatalf("NextDepartures = %v, want %v", got, want)
		}
	})
	t.Run("zero_leg_duration_skips_duration_filter", func(t *testing.T) {
		itinerary := planItinerary(t,
			`{"legs":[{"mode":"SUBWAY","transitLeg":true,"route":{"shortName":"4호선","gtfsId":"seoul:RR_4"},
		 "start":{"scheduledTime":"2026-09-14T14:00:00+09:00"},"nextLegs":[
		 {"start":{"scheduledTime":"2026-09-14T14:05:00+09:00"},"duration":4860}]}]}`)
		want := []string{"2026-09-14T14:05:00+09:00"}
		if got := itinerary.Legs[0].NextDepartures; !reflect.DeepEqual(got, want) {
			t.Fatalf("NextDepartures = %v, want %v", got, want)
		}
	})
}
