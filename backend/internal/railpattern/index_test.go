package railpattern

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// loadSample 은 완행과 급행이 섞인 노선(가~마), 순환선(1~20), 응암에 두 번 서는 노선, 두 갈래가 다에서 모이는 노선(9호선)을
// 읽는다. 1호선 완행은 1번, 급행은 2번 승강장에 서고, 나에도 서는 급행만 다에서 3번에 선다. 9호선은 가에서 온 열차가 1번,
// 나에서 온 열차가 2번에 선다. 4호선 급행은 가에서 온 열차가 나에서 1번에 서고, 나에서 출발하는 열차는 번호를 모른다.
func loadSample(t *testing.T) *Index {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rail-patterns.json")
	data := `{"patterns":[
	 {"line":"1호선","express":false,"stations":["가","나","다","라","마"],"seconds":[0,100,200,300,400],
	  "platforms":["1","1","1","1",""]},
	 {"line":"1호선","express":true,"stations":["가","다","마"],"seconds":[0,150,300],"platforms":["2","2",""]},
	 {"line":"1호선","express":false,"stations":["마","라","다","나","가"],"seconds":[0,100,200,300,400]},
	 {"line":"2호선","express":false,"seconds":[],
	  "stations":["1","2","3","4","5","6","7","8","9","10","11","12","13","14","15","16","17","18","19","20","1"]},
	 {"line":"2호선","express":false,"seconds":[],
	  "stations":["1","20","19","18","17","16","15","14","13","12","11","10","9","8","7","6","5","4","3","2","1"]},
	 {"line":"6호선","express":false,"stations":["응암","역촌","불광","구산","응암","새절","증산"],"seconds":[],
	  "platforms":["1","","","","2","",""]},
	 {"line":"9호선","express":false,"stations":["가","다","라"],"seconds":[],"platforms":["","1",""]},
	 {"line":"9호선","express":false,"stations":["나","다","라"],"seconds":[],"platforms":["","2",""]},
	 {"line":"9호선","express":false,"stations":["다","라"],"seconds":[]},
	 {"line":"1호선","express":true,"stations":["가","나","다","마"],"seconds":[0,100,200,350],
	  "platforms":["2","2","3",""]},
	 {"line":"4호선","express":true,"stations":["가","나","다"],"seconds":[],"platforms":["","1",""]},
	 {"line":"4호선","express":true,"stations":["나","다"],"seconds":[]}],
	 "trips":{"완행":0,"급행":1,"순환":3}}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	index, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func TestIndexFindService(t *testing.T) {
	index := loadSample(t)
	cases := []struct {
		name   string
		train  Train
		target string
		want   Service
	}{
		{"express_reported_as_express_skips_target_not_stopping",
			Train{Line: "1호선", Station: "가", Next: "나", Destination: "마", Express: true}, "라",
			Service{Stops: false, Express: true, Platform: "2"}},
		{"local_stops_at_target",
			Train{Line: "1호선", Station: "가", Next: "나", Destination: "마"}, "라",
			Service{Stops: true, Platform: "1"}},
		{"unknown_destination_assumed_to_stop",
			Train{Line: "1호선", Station: "가", Next: "나", Destination: "바"}, "라",
			Service{Stops: true}},
		{"loop_train_keeps_running_past_terminal",
			Train{Line: "2호선", Station: "18", Next: "19", Destination: "1"}, "3",
			Service{Stops: true}},
		{"station_visited_twice_uses_visit_heading_next",
			Train{Line: "6호선", Station: "응암", Next: "새절", Destination: "증산"}, "증산",
			Service{Stops: true, Platform: "2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := index.FindService(tc.train, tc.target); got != tc.want {
				t.Fatalf("FindService = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestIndexFindServiceByLocation(t *testing.T) {
	index := loadSample(t)
	cases := []struct {
		name  string
		train Train
		want  Service
	}{
		{"merging_station_platform_follows_branch_train_came_from",
			Train{Line: "9호선", Station: "다", Next: "라", Destination: "라", Location: "나"},
			Service{Stops: true, Platform: "2"}},
		{"merging_station_platform_unknown_when_train_already_there",
			Train{Line: "9호선", Station: "다", Next: "라", Destination: "라", Location: "다"},
			Service{Stops: true}},
		{"express_at_station_it_skips_keeps_its_own_pattern",
			Train{Line: "1호선", Station: "다", Next: "라", Destination: "마", Location: "나", Express: true},
			Service{Stops: true, Express: true}},
		{"express_already_at_station_platform_unknown",
			Train{Line: "4호선", Station: "나", Next: "다", Destination: "다", Location: "나", Express: true},
			Service{Stops: true, Express: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := index.FindService(tc.train, tc.train.Destination); got != tc.want {
				t.Fatalf("FindService = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestIndexSameDirection(t *testing.T) {
	index := loadSample(t)
	cases := []struct {
		name                         string
		line, station, first, second string
		want                         bool
	}{
		{"express_and_local_next_stations_same_way", "1호선", "가", "나", "다", true},
		{"stations_on_both_sides_differ", "1호선", "다", "나", "라", false},
		{"loop_line_neighbors_on_both_sides_differ", "2호선", "2", "1", "3", false},
		{"station_visited_twice_leaves_two_ways", "6호선", "응암", "역촌", "새절", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := index.SameDirection(tc.line, tc.station, tc.first, tc.second); got != tc.want {
				t.Fatalf("SameDirection(%s, %s, %s, %s) = %v, want %v", tc.line, tc.station, tc.first, tc.second, got, tc.want)
			}
		})
	}
}

func TestIndexStationsAfter(t *testing.T) {
	t.Run("express_trip_returns_only_its_own_stops", func(t *testing.T) {
		want := []string{"다", "마"}
		if got := loadSample(t).StationsAfter("급행", "가(1호선)"); !reflect.DeepEqual(got, want) {
			t.Fatalf("StationsAfter = %v, want %v", got, want)
		}
	})
	t.Run("loop_trip_continues_past_terminal", func(t *testing.T) {
		want := []string{"1", "2", "3"}
		if got := loadSample(t).StationsAfter("순환", "20"); len(got) < 3 || !reflect.DeepEqual(got[:3], want) {
			t.Fatalf("StationsAfter = %v, want prefix %v", got, want)
		}
	})
}
