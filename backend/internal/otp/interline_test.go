package otp

import (
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
)

func planInterlinedItinerary(t *testing.T) Itinerary {
	return planItinerary(t, `{"start":"2026-10-06T07:55:00+09:00","end":"2026-10-06T08:10:00+09:00",
	 "numberOfTransfers":0,"legs":[
	 {"mode":"WALK","start":{"scheduledTime":"2026-10-06T07:55:00+09:00"},
	  "end":{"scheduledTime":"2026-10-06T07:56:00+09:00"},"from":{"name":"Origin"},"to":{"name":"왕십리(2호선)"}},
	 {"mode":"SUBWAY","transitLeg":true,"headsign":"성수","route":{"shortName":"2호선","gtfsId":"seoul:M_2"},
	  "duration":270,"distance":2500,
	  "start":{"scheduledTime":"2026-10-06T07:56:00+09:00"},"end":{"scheduledTime":"2026-10-06T08:00:30+09:00"},
	  "from":{"name":"왕십리(2호선)","stop":{"gtfsId":"seoul:RS_W"}},"to":{"name":"성수","lat":37.5446,"lon":127.056,
	  "stop":{"gtfsId":"seoul:RS_SS"}},"legGeometry":{"points":"odgdF{|jfWfuAk_AnPwt@"},
	  "intermediatePlaces":[{"name":"한양대","arrival":{"scheduledTime":"2026-10-06T07:57:30+09:00"}},
	                        {"name":"뚝섬","arrival":{"scheduledTime":"2026-10-06T07:59:00+09:00"}}]},
	 {"mode":"SUBWAY","transitLeg":true,"interlineWithPreviousLeg":true,"headsign":"성수",
	  "route":{"shortName":"2호선","gtfsId":"seoul:M_2"},"duration":180,"distance":1400,
	  "start":{"scheduledTime":"2026-10-06T08:01:30+09:00"},"end":{"scheduledTime":"2026-10-06T08:04:30+09:00"},
	  "from":{"name":"성수","stop":{"gtfsId":"seoul:RS_SS"}},"to":{"name":"구의(광진구청)"},
	  "intermediatePlaces":[{"name":"건대입구(2호선)","arrival":{"scheduledTime":"2026-10-06T08:03:00+09:00"}}],
	  "legGeometry":{"points":"w|cdF_snfWfYoqA"}},
	 {"mode":"WALK","start":{"scheduledTime":"2026-10-06T08:04:30+09:00"},
	  "end":{"scheduledTime":"2026-10-06T08:10:00+09:00"},"from":{"name":"구의(광진구청)"},"to":{"name":"Destination"}}]}`)
}

// 같은 열차를 이어 탄 구간(interlineWithPreviousLeg)은 앞 구간에 합쳐 한 구간이 된다. 이어 탄 역(성수)은 중간 정차가
// 되고 뒤 정차의 초는 앞 구간 출발 기준으로 옮기며, 경로선은 이어 붙인다. 이어 타지 않은 구간은 그대로 둔다.
// 경로선 odgdF{|jfWfuAk_AnPwt@ = (37.5612,127.0371) (37.5474,127.0474) (37.5446,127.056),
// w|cdF_snfWfYoqA = (37.5446,127.056) (37.5404,127.0692).
func TestJoinInterlined(t *testing.T) {
	itinerary := planInterlinedItinerary(t)
	if len(itinerary.Legs) != 3 {
		t.Fatalf("legs=%d, want 3(도보·2호선·도보)", len(itinerary.Legs))
	}

	t.Run("interlined_leg_merged_into_previous", func(t *testing.T) {
		checkJoinInterlinedInterlinedLegMergedIntoPrevious(t, itinerary)
	})
	t.Run("legs_without_interline_kept", func(t *testing.T) {
		checkJoinInterlinedLegsWithoutInterlineKept(t, itinerary)
	})
}

func checkJoinInterlinedInterlinedLegMergedIntoPrevious(t *testing.T, itinerary Itinerary) {
	joined := itinerary.Legs[1]
	if joined.FromName != "왕십리(2호선)" || joined.ToName != "구의(광진구청)" || joined.End != "2026-10-06T08:04:30+09:00" ||
		joined.DurationSeconds != 510 || joined.DistanceMeters != 3900 || joined.FromStopID != "seoul:RS_W" ||
		joined.NextStop != "한양대" || joined.Headsign != "내선순환 잠실·강남" {
		t.Errorf("합친 구간: %+v", joined)
	}
	// 출발 07:56 기준: 성수 도착 08:00:30 = 270초, 이어 탄 뒤 건대입구 08:03:00 = 420초
	wantStops := []Stop{{Name: "한양대", OffsetSeconds: 90}, {Name: "뚝섬", OffsetSeconds: 180},
		{Name: "성수", Latitude: 37.5446, Longitude: 127.056, StopID: "seoul:RS_SS", OffsetSeconds: 270},
		{Name: "건대입구(2호선)", OffsetSeconds: 420}}
	if !reflect.DeepEqual(joined.Stops, wantStops) {
		t.Errorf("Stops = %+v, want %+v", joined.Stops, wantStops)
	}
	wantPoints := []crossing.Point{{Latitude: 37.5612, Longitude: 127.0371}, {Latitude: 37.5474, Longitude: 127.0474},
		{Latitude: 37.5446, Longitude: 127.056}, {Latitude: 37.5404, Longitude: 127.0692}}
	if got := crossing.DecodePolyline(joined.Polyline); !reflect.DeepEqual(got, wantPoints) {
		t.Errorf("경로선 = %v, want %v", got, wantPoints)
	}
}

func checkJoinInterlinedLegsWithoutInterlineKept(t *testing.T, itinerary Itinerary) {
	if itinerary.Legs[0].ToName != "왕십리(2호선)" || itinerary.Legs[2].Mode != "WALK" ||
		itinerary.Legs[2].FromName != "구의(광진구청)" {
		t.Errorf("앞 도보=%+v 뒤 도보=%+v", itinerary.Legs[0], itinerary.Legs[2])
	}
}
