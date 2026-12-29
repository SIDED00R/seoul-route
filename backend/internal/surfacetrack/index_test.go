package surfacetrack

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// 위도 37.5 에서 동쪽으로 약 1.8km 가는 지상 선로 10 과, 위도 37.51 에서 나란히 가는 터널 선로 11. 위도 0.0001도는 약 11m 다.
const railWays = "ref,way_id,seq,node_id,lat,lon,surface\n" +
	"2,10,0,100,37.500000,127.000000,1\n2,10,1,101,37.500000,127.020000,1\n" +
	"2,11,0,102,37.510000,127.000000,0\n2,11,1,103,37.510000,127.020000,0\n" +
	"2,12,0,104,37.520000,127.020000,1\n2,12,1,105,37.521000,127.020000,1\n"

func writeCSV(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rail-ways.csv")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIndexCoversAll(t *testing.T) {
	index, err := Load(writeCSV(t, railWays))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		points []geo.Point
		want   bool
	}{
		{"along_middle_of_long_segment_true",
			[]geo.Point{{Latitude: 37.50015, Longitude: 127.0093}, {Latitude: 37.49985, Longitude: 127.0117}}, true},
		{"one_point_on_road_beside_track_false",
			[]geo.Point{{Latitude: 37.5, Longitude: 127.0093}, {Latitude: 37.50025, Longitude: 127.0117}}, false},
		{"above_tunnel_false", []geo.Point{{Latitude: 37.51, Longitude: 127.0093}}, false},
		{"between_separate_ways_false", []geo.Point{{Latitude: 37.515, Longitude: 127.02}}, false},
		{"no_points_false", nil, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := index.CoversAll(testCase.points); got != testCase.want {
				t.Errorf("CoversAll(%v) = %v, want %v", testCase.points, got, testCase.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	t.Run("file_without_surface_column_rejected", func(t *testing.T) {
		if index, err := Load(writeCSV(t, "ref,way_id,seq,node_id,lat,lon\n2,10,0,100,37.5,127.0\n")); err == nil {
			t.Errorf("Load = %+v, want an error for the missing column", index)
		}
	})
}
