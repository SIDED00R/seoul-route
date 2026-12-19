package ktdb

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// loadDobong 은 파일럿 도봉 승강장(RS_ACC1_S-1-1902) 하나만 지나는 trip 으로 Load 한다. 도봉산(1호선)은 없다.
func loadDobong(t *testing.T, latitude, longitude string) *Subway {
	t.Helper()
	directory := writeFixture(t)
	files := map[string]string{
		"stops.txt": "\xef\xbb\xbfstop_id,stop_name,stop_lat,stop_lon\n" +
			"RS_ACC1_S-1-1902,도봉," + latitude + "," + longitude + "\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence,pickup_type,drop_off_type,timepoint\n" +
			"RR_1_Ord001,05:30:00,05:30:00,RS_ACC1_S-1-1902,3,0,0,1\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bounds := BoundingBox{MinLongitude: 126.70, MinLatitude: 37.38, MaxLongitude: 127.25, MaxLatitude: 37.75}
	subway, err := Load(directory, bounds)
	if err != nil {
		t.Fatal(err)
	}
	return subway
}

func TestFixStopCoordinates(t *testing.T) {
	// 파일럿 도봉 행은 도봉산 자리에서 도봉 자리로 옮겨지고, 픽스처에 없는 도봉산(1호선)은 적용하지 못한 보정으로 남는다.
	t.Run("original_coordinates_replaced_and_absent_stop_reported", func(t *testing.T) {
		subway := loadDobong(t, "37.689590000", "127.046060000")
		want := []Row{{"stop_id": "RS_ACC1_S-1-1902", "stop_name": "도봉", "stop_lat": "37.679059", "stop_lon": "127.045495"}}
		missed := []string{"RS_ACC1_S-1-1903"}
		if !reflect.DeepEqual(subway.Stops, want) || !reflect.DeepEqual(subway.CoordinateFixMissed, missed) {
			t.Errorf("Stops = %v, CoordinateFixMissed = %v, want %v, %v", subway.Stops, subway.CoordinateFixMissed, want,
				missed)
		}
	})
	t.Run("latitude_only_match_left_unchanged_and_reported", func(t *testing.T) {
		subway := loadDobong(t, "37.689590000", "127.100000000")
		want := []Row{{"stop_id": "RS_ACC1_S-1-1902", "stop_name": "도봉", "stop_lat": "37.689590000",
			"stop_lon": "127.100000000"}}
		missed := []string{"RS_ACC1_S-1-1902", "RS_ACC1_S-1-1903"}
		if !reflect.DeepEqual(subway.Stops, want) || !reflect.DeepEqual(subway.CoordinateFixMissed, missed) {
			t.Errorf("Stops = %v, CoordinateFixMissed = %v, want %v, %v", subway.Stops, subway.CoordinateFixMissed, want,
				missed)
		}
	})
	t.Run("longitude_only_match_left_unchanged_and_reported", func(t *testing.T) {
		subway := loadDobong(t, "37.700000000", "127.046060000")
		want := []Row{{"stop_id": "RS_ACC1_S-1-1902", "stop_name": "도봉", "stop_lat": "37.700000000",
			"stop_lon": "127.046060000"}}
		missed := []string{"RS_ACC1_S-1-1902", "RS_ACC1_S-1-1903"}
		if !reflect.DeepEqual(subway.Stops, want) || !reflect.DeepEqual(subway.CoordinateFixMissed, missed) {
			t.Errorf("Stops = %v, CoordinateFixMissed = %v, want %v, %v", subway.Stops, subway.CoordinateFixMissed, want,
				missed)
		}
	})
}
