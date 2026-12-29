package railpath

import (
	"fmt"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/geo"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

func way(id int64, nodes ...osm.RailNode) osm.RailWay {
	return osm.RailWay{Reference: "2", ID: id, Nodes: nodes}
}

func node(id int64, latitude, longitude float64) osm.RailNode {
	return osm.RailNode{ID: id, Latitude: latitude, Longitude: longitude}
}

func TestGraphPath(t *testing.T) {
	// 남북으로 곧은 선로가 중간(37.505)에서 동쪽으로 꺾였다가 돌아온다. 역 둘은 선로 양 끝 근처.
	t.Run("bent_track_followed_through_corner_in_steps", checkGraphPathBentTrackFollowedThroughCorner)
	// 상·하행 선로는 서로 이어져 있지 않다. 두 역이 서로 다른 선로에 더 가까워도 한 선로로 잇는다.
	t.Run("stations_nearer_different_parallel_tracks_joined_on_one", checkGraphPathParallelTracksJoinedOnOne)
	t.Run("disconnected_tracks_return_false", checkGraphPathDisconnectedTracksReturnFalse)
	t.Run("no_track_near_destination_returns_false", checkGraphPathNoTrackNearDestinationReturnsFalse)
	// 두 역은 300m 떨어져 있는데 선로는 3km 를 돌아간다.
	t.Run("detour_over_limit_returns_false", checkGraphPathDetourOverLimitReturnsFalse)
}

func checkGraphPathBentTrackFollowedThroughCorner(t *testing.T) {
	graph := NewGraph([]osm.RailWay{
		way(1, node(1, 37.500, 127.000), node(2, 37.505, 127.000)),
		way(2, node(2, 37.505, 127.000), node(3, 37.505, 127.003), node(4, 37.510, 127.003)),
	})
	points, ok := graph.Path(
		geo.Point{Latitude: 37.5001, Longitude: 127.0002},
		geo.Point{Latitude: 37.5099, Longitude: 127.0028},
	)
	if !ok {
		t.Fatal("Path ok = false, want true")
	}
	// 40m 간격 점 34개, 21번째가 꺾이는 노드다.
	got := fmt.Sprintf("%d %.6f %.6f %.6f", len(points), points[0], points[20], points[len(points)-1])
	want := "34 {37.500357 127.000000} {37.505000 127.003000} {37.509643 127.003000}"
	if got != want {
		t.Errorf("Path = %s, want %s", got, want)
	}
}

func checkGraphPathParallelTracksJoinedOnOne(t *testing.T) {
	graph := NewGraph([]osm.RailWay{
		way(1, node(1, 37.500, 127.0000), node(2, 37.510, 127.0000)),
		way(2, node(3, 37.500, 127.0001), node(4, 37.510, 127.0001)),
	})
	points, ok := graph.Path(
		geo.Point{Latitude: 37.501, Longitude: 126.9999},
		geo.Point{Latitude: 37.509, Longitude: 127.0002},
	)
	if !ok {
		t.Fatal("Path ok = false, want true")
	}
	got := fmt.Sprintf("%.6f %.6f", points[0], points[len(points)-1])
	if want := "{37.501071 127.000000} {37.508929 127.000000}"; got != want {
		t.Errorf("Path ends = %s, want %s", got, want)
	}
}

func checkGraphPathDisconnectedTracksReturnFalse(t *testing.T) {
	graph := NewGraph([]osm.RailWay{
		way(1, node(1, 37.500, 127.000), node(2, 37.502, 127.000)),
		way(2, node(3, 37.508, 127.000), node(4, 37.510, 127.000)),
	})
	from, to := geo.Point{Latitude: 37.5, Longitude: 127.0}, geo.Point{Latitude: 37.51, Longitude: 127.0}
	if points, ok := graph.Path(from, to); ok {
		t.Errorf("Path = %v, want no path", points)
	}
}

func checkGraphPathNoTrackNearDestinationReturnsFalse(t *testing.T) {
	graph := NewGraph([]osm.RailWay{way(1, node(1, 37.500, 127.000), node(2, 37.502, 127.000))})
	from, to := geo.Point{Latitude: 37.5, Longitude: 127.0}, geo.Point{Latitude: 37.6, Longitude: 127.0}
	if points, ok := graph.Path(from, to); ok {
		t.Errorf("Path = %v, want no path", points)
	}
}

func checkGraphPathDetourOverLimitReturnsFalse(t *testing.T) {
	graph := NewGraph([]osm.RailWay{way(1, node(1, 37.500, 127.000), node(2, 37.513, 127.000),
		node(3, 37.513, 127.0034), node(4, 37.500, 127.0034))})
	from, to := geo.Point{Latitude: 37.5, Longitude: 127.0}, geo.Point{Latitude: 37.5, Longitude: 127.0034}
	if points, ok := graph.Path(from, to); ok {
		t.Errorf("Path = %v, want no path", points)
	}
}
