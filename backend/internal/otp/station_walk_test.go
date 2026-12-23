package otp

import (
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

func planStationWalkItinerary(t *testing.T) Itinerary {
	return planItinerary(t, `{"legs":[
	 {"mode":"WALK","from":{"name":"Origin"},"to":{"name":"시청","lat":37.5657,"lon":126.9769},
	  "start":{"scheduledTime":"2026-01-05T08:00:00+09:00"},"end":{"scheduledTime":"2026-01-05T08:08:00+09:00"},
	  "duration":480,"distance":500,"legGeometry":{"points":"wogdFor~eWgEkHgEgEkCoA"},
	  "steps":[{"relativeDirection":"DEPART","distance":170,"lat":37.5630,"lon":126.9740},
	           {"relativeDirection":"LEFT","distance":226,"lat":37.5640,"lon":126.9755},
	           {"relativeDirection":"ENTER_STATION","lat":37.5650,"lon":126.9765,"streetName":"시청 4번 출구",
	            "feature":{"name":"시청 4번 출구"}},
	           {"relativeDirection":"LEFT","distance":104,"lat":37.5650,"lon":126.9765}]},
	 {"mode":"WALK","from":{"name":"을지로입구","lat":37.5660,"lon":126.9826},"to":{"name":"Destination"},
	  "distance":704,"legGeometry":{"points":"obhdFgh`+"`"+`fW{@wBg@gJcBg^"},
	  "steps":[{"relativeDirection":"DEPART","distance":44,"lat":37.5660,"lon":126.9826},
	           {"relativeDirection":"EXIT_STATION","lat":37.5663,"lon":126.9832,"feature":{"name":"을지로입구 4번 출구"}},
	           {"relativeDirection":"LEFT","distance":200,"lat":37.5663,"lon":126.9832},
	           {"relativeDirection":"RIGHT","distance":460,"lat":37.5665,"lon":126.9850}]},
	 {"mode":"WALK","from":{"name":"A"},"to":{"name":"B"},"distance":320,
	  "legGeometry":{"points":"_f{cF_ucfWgEgEoKoKgEgE"},
	  "steps":[{"relativeDirection":"DEPART","distance":30,"lat":37.50,"lon":127.00},
	           {"relativeDirection":"EXIT_STATION","lat":37.501,"lon":127.001,"feature":{"name":"A 1번 출구"}},
	           {"relativeDirection":"LEFT","distance":250,"lat":37.501,"lon":127.001},
	           {"relativeDirection":"ENTER_STATION","lat":37.503,"lon":127.003,"feature":{"name":"B 2번 출구"}},
	           {"relativeDirection":"RIGHT","distance":40,"lat":37.503,"lon":127.003}]},
	 {"mode":"WALK","to":{"name":"D"},"distance":400,"legGeometry":{"points":"_f{cF_ucfWgEgEgEgEgEgE"},
	  "steps":[{"relativeDirection":"DEPART","distance":100,"lat":37.50,"lon":127.00},
	           {"relativeDirection":"ENTER_STATION","lat":37.501,"lon":127.001,"feature":{"name":"E 1번 출구"}},
	           {"relativeDirection":"LEFT","distance":150,"lat":37.501,"lon":127.001},
	           {"relativeDirection":"EXIT_STATION","lat":37.502,"lon":127.002,"feature":{"name":"E 5번 출구"}},
	           {"relativeDirection":"RIGHT","distance":150,"lat":37.502,"lon":127.002}]},
	 {"mode":"WALK","to":{"name":"C"},"distance":300,"legGeometry":{"points":"wogdFor~eWgEkHgEgE"},
	  "steps":[{"relativeDirection":"DEPART","distance":170,"lat":37.5630,"lon":126.9740},
	           {"relativeDirection":"LEFT","distance":130,"lat":37.5640,"lon":126.9755}]}
	]}`)
}

// 역으로 들어가는 도보: 출입구(ENTER_STATION)에서 끝나고, 역 안 통로(출입구→승강장)는 경로선·steps 에서 빠진다.
// 역에서 나오는 도보: 출입구(EXIT_STATION)에서 시작한다. 둘 다 지나는 환승 도보는 양끝을 자른다. 거리·시각은 그대로다.
func TestTrimStationWalk(t *testing.T) {
	itinerary := planStationWalkItinerary(t)
	if len(itinerary.Legs) != 5 {
		t.Fatalf("legs=%d, want 5", len(itinerary.Legs))
	}

	t.Run("walk_into_station_ends_at_entrance", func(t *testing.T) {
		checkTrimStationWalkIntoStationEndsAtEntrance(t, itinerary)
	})
	t.Run("walk_out_of_station_starts_at_exit", func(t *testing.T) {
		checkTrimStationWalkOutOfStationStartsAtExit(t, itinerary)
	})
	t.Run("transfer_walk_trimmed_at_both_entrances", func(t *testing.T) {
		checkTrimStationWalkTransferWalkTrimmedAtBothEntrances(t, itinerary)
	})
	t.Run("walk_passing_through_station_untouched", func(t *testing.T) {
		checkTrimStationWalkPassingThroughStationUntouched(t, itinerary)
	})
	t.Run("walk_without_entrance_untouched", func(t *testing.T) {
		checkTrimStationWalkWithoutEntranceUntouched(t, itinerary)
	})
}

func checkTrimStationWalkIntoStationEndsAtEntrance(t *testing.T, itinerary Itinerary) {
	walk := itinerary.Legs[0]
	if walk.ToName != "시청 4번 출구" || walk.ToLatitude != 37.5650 || walk.ToLongitude != 126.9765 ||
		len(walk.Steps) != 3 || walk.Steps[2].Direction != "ENTER_STATION" || walk.DistanceMeters != 500 ||
		walk.End != "2026-01-05T08:08:00+09:00" || walk.DurationSeconds != 480 {
		t.Errorf("들어가는 도보: %+v", walk)
	}
	want := []geo.Point{
		{Latitude: 37.5630, Longitude: 126.9740},
		{Latitude: 37.5640, Longitude: 126.9755},
		{Latitude: 37.5650, Longitude: 126.9765},
	}
	if got := geo.DecodePolyline(walk.Polyline); !reflect.DeepEqual(got, want) {
		t.Errorf("경로선 = %v, want %v", got, want)
	}
}

func checkTrimStationWalkOutOfStationStartsAtExit(t *testing.T, itinerary Itinerary) {
	walk := itinerary.Legs[1]
	if walk.FromName != "을지로입구 4번 출구" || walk.FromLatitude != 37.5663 || walk.Steps[0].Direction != "EXIT_STATION" ||
		walk.DistanceMeters != 704 || walk.ToName != "Destination" {
		t.Errorf("나오는 도보: %+v", walk)
	}
	want := []geo.Point{
		{Latitude: 37.5663, Longitude: 126.9832},
		{Latitude: 37.5665, Longitude: 126.9850},
		{Latitude: 37.5670, Longitude: 126.9900},
	}
	if got := geo.DecodePolyline(walk.Polyline); !reflect.DeepEqual(got, want) {
		t.Errorf("경로선 = %v, want %v", got, want)
	}
}

func checkTrimStationWalkTransferWalkTrimmedAtBothEntrances(t *testing.T, itinerary Itinerary) {
	walk := itinerary.Legs[2]
	if walk.FromName != "A 1번 출구" || walk.ToName != "B 2번 출구" || len(walk.Steps) != 3 || walk.DistanceMeters != 320 {
		t.Errorf("환승 도보: %+v", walk)
	}
	want := []geo.Point{{Latitude: 37.501, Longitude: 127.001}, {Latitude: 37.503, Longitude: 127.003}}
	if got := geo.DecodePolyline(walk.Polyline); !reflect.DeepEqual(got, want) {
		t.Errorf("경로선 = %v, want %v", got, want)
	}
}

// 역을 지나가기만 하는 도보(대합실 통로로 큰길 건넘): 들어갔다 나오므로 자르지 않는다.
func checkTrimStationWalkPassingThroughStationUntouched(t *testing.T, itinerary Itinerary) {
	walk := itinerary.Legs[3]
	if walk.ToName != "D" || walk.Polyline != "_f{cF_ucfWgEgEgEgEgEgE" || len(walk.Steps) != 5 ||
		walk.DistanceMeters != 400 {
		t.Errorf("지나가는 도보가 잘렸다: %+v", walk)
	}
}

func checkTrimStationWalkWithoutEntranceUntouched(t *testing.T, itinerary Itinerary) {
	walk := itinerary.Legs[4]
	if walk.ToName != "C" || walk.DistanceMeters != 300 || walk.Polyline != "wogdFor~eWgEkHgEgE" ||
		len(walk.Steps) != 2 {
		t.Errorf("출입구 없는 도보가 바뀌었다: %+v", walk)
	}
}
