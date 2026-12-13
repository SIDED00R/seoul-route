package geo

import (
	"math"
	"testing"
)

// 서울 위도에서 경도 0.0001° ≈ 8.8m, 위도 0.0001° ≈ 11.1m.
func square(lat, lon, half float64) [][2]float64 {
	return [][2]float64{{lon - half, lat - half}, {lon + half, lat - half}, {lon + half, lat + half},
		{lon - half, lat + half}, {lon - half, lat - half}}
}

// 기대 거리는 하버사인으로 잰 값이다. 평면 근사와의 차이는 0.5m 안이다.
func TestDistanceToPolygonMeters(t *testing.T) {
	box := [][][2]float64{square(37.5, 127.0, 0.0002)}
	// ㅁ자 건물의 가운데 마당(구멍)은 건물 안이 아니다.
	withHole := [][][2]float64{square(37.5, 127.0, 0.0004), square(37.5, 127.0, 0.0002)}
	cases := []struct {
		name     string
		lat, lon float64
		rings    [][][2]float64
		want     float64
	}{
		{"point_inside_returns_zero", 37.5, 127.0, box, 0},
		{"point_east_of_edge_returns_edge_distance", 37.5, 127.0005, box, 26.47},
		{"point_beyond_corner_returns_corner_distance", 37.5005, 127.0005, box, 42.58},
		{"point_in_hole_returns_inner_wall_distance", 37.5, 127.0, withHole, 17.64},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DistanceToPolygonMeters(tc.lat, tc.lon, tc.rings); math.Abs(got-tc.want) > 0.5 {
				t.Errorf("DistanceToPolygonMeters =%v, want %v", got, tc.want)
			}
		})
	}
}
