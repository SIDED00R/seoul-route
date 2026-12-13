package crossing

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDecodePolyline(t *testing.T) {
	// Google 예제: (38.5,-120.2) (40.7,-120.95) (43.252,-126.453) ↔ "_p~iF~ps|U_ulLnnqC_mqNvxq`@"
	t.Run("google_example_decodes_to_points", func(t *testing.T) {
		want := []Point{{38.5, -120.2}, {40.7, -120.95}, {43.252, -126.453}}
		if got := DecodePolyline("_p~iF~ps|U_ulLnnqC_mqNvxq`@"); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
	t.Run("empty_string_returns_no_points", func(t *testing.T) {
		if got := DecodePolyline(""); len(got) != 0 {
			t.Fatalf("got %v, want none", got)
		}
	})
	t.Run("point_with_truncated_longitude_dropped", func(t *testing.T) {
		if got := DecodePolyline("_p~iF"); len(got) != 0 {
			t.Fatalf("got %v, want none", got)
		}
	})
}

// 테헤란로 방향(동서) 300m 도보 경로. 위도 1e-5 도 ≈ 1.1m, 경도 1e-5 도 ≈ 0.89m(서울).
func TestIndexCountAlong(t *testing.T) {
	path := []Point{{37.5000, 127.0300}, {37.5000, 127.0310}, {37.5000, 127.0320}, {37.5000, 127.0334}}

	t.Run("crossings_within_radius_counted_and_near_pairs_merged", func(t *testing.T) {
		index := New([]Point{
			{37.50003, 127.0305},  // 경로에서 3.3m → 셈
			{37.50010, 127.0315},  // 11m → 안 셈
			{37.50002, 127.0325},  // 2.2m → 셈
			{37.49998, 127.03258}, // 위 노드에서 약 8m(중앙분리대 반대편) → 병합
			{37.50000, 127.0400},  // 경로 밖(멀리) → 안 셈
			{37.5000, 127.0334},   // 경로 끝점 위 → 셈
		})
		if got := index.CountAlong(path); got != 3 {
			t.Fatalf("count=%d, want 3", got)
		}
	})
	t.Run("nil_index_counts_zero", func(t *testing.T) {
		var index *Index
		if got := index.CountAlong(path); got != 0 {
			t.Fatalf("count=%d, want 0", got)
		}
	})
}

func TestLoad(t *testing.T) {
	t.Run("columns_found_by_header_name", func(t *testing.T) {
		csvPath := filepath.Join(t.TempDir(), "c.csv")
		if err := os.WriteFile(csvPath, []byte("osm_id,lon,lat\n1,127.0305,37.50003\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		index, err := Load(csvPath)
		if err != nil {
			t.Fatal(err)
		}
		path := []Point{{37.5000, 127.0300}, {37.5000, 127.0310}}
		if got := index.CountAlong(path); got != 1 {
			t.Fatalf("count=%d, want 1", got)
		}
	})
	t.Run("missing_lat_lon_columns_returns_error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "c.csv")
		if err := os.WriteFile(path, []byte("x,y\n1,2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal("Load = nil error, want error")
		}
	})
}
