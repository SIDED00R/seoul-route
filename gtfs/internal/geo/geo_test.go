package geo

import (
	"fmt"
	"testing"
)

// 위도 0.001도 ≈ 111.2m, 서울 위도에서 경도 0.001도 ≈ 88.2m.
func TestDistanceMeters(t *testing.T) {
	t.Run("north_south_0_001_degree_is_111_meters", func(t *testing.T) {
		if got := fmt.Sprintf("%.1f", DistanceMeters(Point{37.5, 127.0}, Point{37.501, 127.0})); got != "111.2" {
			t.Errorf("DistanceMeters =%s, want 111.2", got)
		}
	})
	t.Run("east_west_0_001_degree_is_88_meters", func(t *testing.T) {
		if got := fmt.Sprintf("%.1f", DistanceMeters(Point{37.501, 127.0}, Point{37.501, 127.001})); got != "88.2" {
			t.Errorf("DistanceMeters =%s, want 88.2", got)
		}
	})
}

func TestCumulativeMeters(t *testing.T) {
	t.Run("points_get_running_distance_from_first", func(t *testing.T) {
		got := fmt.Sprintf("%.1f", CumulativeMeters([]Point{{37.5, 127.0}, {37.501, 127.0}, {37.501, 127.001}}))
		if got != "[0.0 111.2 199.4]" {
			t.Errorf("CumulativeMeters = %s, want [0.0 111.2 199.4]", got)
		}
	})
}

func TestProject(t *testing.T) {
	first, second := Point{37.5, 127.0}, Point{37.502, 127.0}
	t.Run("point_beside_segment_projects_to_middle", func(t *testing.T) {
		meters, fraction := Project(Point{37.501, 127.001}, first, second) // 선분 가운데에서 동쪽으로 88m
		if got := fmt.Sprintf("%.1f %.2f", meters, fraction); got != "88.2 0.50" {
			t.Errorf("Project = %s, want 88.2 0.50", got)
		}
	})
	t.Run("point_before_start_clamps_to_start", func(t *testing.T) {
		meters, fraction := Project(Point{37.499, 127.0}, first, second)
		if got := fmt.Sprintf("%.1f %.2f", meters, fraction); got != "111.2 0.00" {
			t.Errorf("Project = %s, want 111.2 0.00", got)
		}
	})
	t.Run("zero_length_segment_returns_start", func(t *testing.T) {
		meters, fraction := Project(Point{37.5, 127.0}, first, first)
		if got := fmt.Sprintf("%.1f %.2f", meters, fraction); got != "0.0 0.00" {
			t.Errorf("Project = %s, want 0.0 0.00", got)
		}
	})
}

func TestLerp(t *testing.T) {
	t.Run("quarter_fraction_returns_quarter_point", func(t *testing.T) {
		got := fmt.Sprintf("%.6f", Lerp(Point{37.5, 127.0}, Point{37.502, 127.0}, 0.25))
		if got != "{37.500500 127.000000}" {
			t.Errorf("Lerp = %s, want {37.500500 127.000000}", got)
		}
	})
}
