package crossing

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// 동쪽으로 곧게 약 300m 가는 경로. 위도 1e-5도는 약 1.1m, 경도 1e-5도는 약 0.88m다.
var eastPath = []geo.Point{{Latitude: 37.5, Longitude: 127.0300}, {Latitude: 37.5, Longitude: 127.0334}}

func crosswalkBetween(startLatitude, startLongitude, endLatitude, endLongitude float64, signalized bool) Crosswalk {
	return Crosswalk{Start: geo.Point{Latitude: startLatitude, Longitude: startLongitude},
		End: geo.Point{Latitude: endLatitude, Longitude: endLongitude}, Signalized: signalized}
}

// roadAt 은 위도 37.5 를 지나는 남북 방향의 약 88m 차도다.
func roadAt(longitude float64) Segment {
	return Segment{{Latitude: 37.4996, Longitude: longitude}, {Latitude: 37.5004, Longitude: longitude}}
}

// roadsAcross 는 횡단보도마다 가운데를 남북으로 지나는 차도를 놓는다.
func roadsAcross(crosswalks []Crosswalk) []Segment {
	var roads []Segment
	for _, crosswalk := range crosswalks {
		roads = append(roads, roadAt((crosswalk.Start.Longitude+crosswalk.End.Longitude)/2))
	}
	return roads
}

var findAlongCases = []struct {
	name       string
	crosswalks []Crosswalk
	path       []geo.Point
	signals    []bool // 찾은 횡단마다 신호 유무
}{
	{"walked_end_to_end_11m_aside_found",
		[]Crosswalk{crosswalkBetween(37.5001, 127.0304, 37.5001, 127.0306, true)}, eastPath, []bool{true}},
	{"walked_in_reverse_direction_found",
		[]Crosswalk{crosswalkBetween(37.5001, 127.0306, 37.5001, 127.0304, false)}, eastPath, []bool{false}},
	{"walked_33m_aside_not_found",
		[]Crosswalk{crosswalkBetween(37.5003, 127.0304, 37.5003, 127.0306, true)}, eastPath, nil},
	{"passed_across_not_found",
		[]Crosswalk{crosswalkBetween(37.49992, 127.0315, 37.50008, 127.0315, true)}, eastPath, nil},
	{"turned_back_midway_not_found",
		[]Crosswalk{crosswalkBetween(37.5, 127.0304, 37.5, 127.0306, true)},
		[]geo.Point{{Latitude: 37.5, Longitude: 127.0300}, {Latitude: 37.5, Longitude: 127.0305},
			{Latitude: 37.5, Longitude: 127.0300}}, nil},
	{"other_end_reached_by_detour_around_block_not_found",
		[]Crosswalk{crosswalkBetween(37.5, 127.0304, 37.5, 127.0306, true)},
		[]geo.Point{{Latitude: 37.5, Longitude: 127.0303}, {Latitude: 37.5, Longitude: 127.0270},
			{Latitude: 37.505, Longitude: 127.0270}, {Latitude: 37.505, Longitude: 127.0340},
			{Latitude: 37.5, Longitude: 127.0340}, {Latitude: 37.5, Longitude: 127.0307}}, nil},
	{"split_by_traffic_island_merged_with_any_signal",
		[]Crosswalk{crosswalkBetween(37.5, 127.0325, 37.5, 127.0326, false),
			crosswalkBetween(37.5, 127.03264, 37.5, 127.03274, true)}, eastPath, []bool{true}},
	{"two_roads_apart_found_separately",
		[]Crosswalk{crosswalkBetween(37.5, 127.0304, 37.5, 127.0306, true),
			crosswalkBetween(37.5, 127.0320, 37.5, 127.0322, false)}, eastPath, []bool{true, false}},
}

func TestIndexFindAlong(t *testing.T) {
	for _, testCase := range findAlongCases {
		t.Run(testCase.name, func(t *testing.T) {
			found := New(testCase.crosswalks, roadsAcross(testCase.crosswalks)).FindAlong(testCase.path)
			if len(found) != len(testCase.signals) {
				t.Fatalf("found = %+v, want %d crossings", found, len(testCase.signals))
			}
			for i, signalized := range testCase.signals {
				if found[i].Signalized != signalized {
					t.Errorf("found[%d].Signalized = %v, want %v", i, found[i].Signalized, signalized)
				}
			}
		})
	}

	t.Run("distances_measured_from_path_start", func(t *testing.T) {
		index := New([]Crosswalk{crosswalkBetween(37.5, 127.0310, 37.5, 127.0312, true)}, []Segment{roadAt(127.0311)})
		found := index.FindAlong(eastPath)
		// 횡단보도는 경로 시작에서 88.3~106.0m 이고, 30%와 70% 지점은 93.6m 와 100.7m 다. 표본 간격(2m)만큼 어긋난다.
		if len(found) != 1 || math.Abs(found[0].StartMeters-93.6) > 2.0 || math.Abs(found[0].EndMeters-100.7) > 2.0 {
			t.Errorf("found = %+v, want one crossing from 93.6 m to 100.7 m", found)
		}
	})
}

var crossedRoadCases = []struct {
	name  string
	roads []Segment
	want  int
}{
	// 길 건너 11m 떨어진 횡단보도의 차도가 건너편에서 끝난다. 삼거리와 지하차도 위가 이렇다.
	{"road_ends_across_street_not_found",
		[]Segment{{{Latitude: 37.5001, Longitude: 127.0305}, {Latitude: 37.5005, Longitude: 127.0305}}}, 0},
	{"only_road_along_path_not_found", []Segment{{eastPath[0], eastPath[1]}}, 0},
	// 방향별로 나뉜 두 차도가 모두 횡단보도 끝 30% 안에 있다.
	{"carriageways_near_both_ends_found", []Segment{roadAt(127.03043), roadAt(127.03057)}, 1},
}

func TestIndexFindAlongCrossedRoad(t *testing.T) {
	crosswalks := []Crosswalk{crosswalkBetween(37.5001, 127.0304, 37.5001, 127.0306, true)}
	for _, testCase := range crossedRoadCases {
		t.Run(testCase.name, func(t *testing.T) {
			if found := New(crosswalks, testCase.roads).FindAlong(eastPath); len(found) != testCase.want {
				t.Errorf("found = %+v, want %d crossings", found, testCase.want)
			}
		})
	}
}

func TestIndexFind(t *testing.T) {
	t.Run("walked_below_road_not_found", func(t *testing.T) {
		crosswalk := crosswalkBetween(37.5, 127.0304, 37.5, 127.0306, true)
		polyline := geo.EncodePolyline(eastPath)
		// 도로 아래 보행로는 걷는 방향과 반대로 적혀 있어도 같은 길이다.
		index := New([]Crosswalk{crosswalk}, []Segment{roadAt(127.0305)}, Segment{eastPath[1], eastPath[0]})
		if found := index.Find(polyline); len(found) != 0 {
			t.Errorf("found = %+v, want none on the path below the road", found)
		}
	})

	t.Run("road_reached_only_below_ground_not_found", func(t *testing.T) {
		// 횡단보도 끝 30% 자리에서 지하보도로 내려가 차도 밑을 지난다.
		start, stairs := geo.Point{Latitude: 37.5, Longitude: 127.0300}, geo.Point{Latitude: 37.5, Longitude: 127.03064}
		end := geo.Point{Latitude: 37.5, Longitude: 127.0310}
		index := New([]Crosswalk{crosswalkBetween(37.5001, 127.0304, 37.5001, 127.0307, true)},
			[]Segment{roadAt(127.0307)}, Segment{stairs, end})
		for _, path := range [][]geo.Point{{start, stairs, end}, {end, stairs, start}} {
			if found := index.FindAlong(path); len(found) != 0 {
				t.Errorf("path %v: found = %+v, want none", path, found)
			}
		}
	})
}

func writeCSV(t *testing.T, content string) string {
	csvPath := filepath.Join(t.TempDir(), "crossings.csv")
	if err := os.WriteFile(csvPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return csvPath
}

func TestLoad(t *testing.T) {
	t.Run("columns_found_by_header_name", func(t *testing.T) {
		index, err := Load(writeCSV(t, "kind,source,signal,end_lon,end_lat,start_lon,start_lat\n"+
			"crosswalk,seoul,1,127.0306,37.5001,127.0304,37.5001\n"+
			"crosswalk,osm,0,127.0322,37.5001,127.0320,37.5001\n"+
			"road,osm,0,127.0305,37.5004,127.0305,37.4996\n"+
			"road,osm,0,127.0321,37.5004,127.0321,37.4996\n"))
		if err != nil {
			t.Fatal(err)
		}
		found := index.FindAlong(eastPath)
		if len(found) != 2 || !found[0].Signalized || found[1].Signalized {
			t.Errorf("found = %+v, want a signalized then an unsignalized crossing", found)
		}
	})

	t.Run("underpass_row_hides_crosswalk_above", func(t *testing.T) {
		index, err := Load(writeCSV(t, "start_lat,start_lon,end_lat,end_lon,signal,source,kind\n"+
			"37.5001,127.0304,37.5001,127.0306,1,seoul,crosswalk\n"+
			"37.4996,127.0305,37.5004,127.0305,0,osm,road\n"+
			"37.50000,127.03000,37.50000,127.03340,0,osm,underpass\n"))
		if err != nil {
			t.Fatal(err)
		}
		if found := index.FindAlong(eastPath); index.Len() != 1 || len(found) != 0 {
			t.Errorf("Len, found = %d, %+v, want 1 crosswalk and no crossing", index.Len(), found)
		}
	})

	t.Run("file_without_road_rows_rejected", func(t *testing.T) {
		if index, err := Load(writeCSV(t, "start_lat,start_lon,end_lat,end_lon,signal,source,kind\n"+
			"37.5001,127.0304,37.5001,127.0306,1,seoul,crosswalk\n")); err == nil {
			t.Errorf("index = %+v, want an error for the missing road rows", index)
		}
	})

	t.Run("old_point_format_rejected", func(t *testing.T) {
		if index, err := Load(writeCSV(t, "osm_id,lat,lon,kind\n1,37.5,127.0,signals\n")); err == nil {
			t.Errorf("index = %+v, want an error for the missing columns", index)
		}
	})
}
