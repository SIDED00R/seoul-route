package otp

import (
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// 북쪽으로 0.001도(약 111m)씩 세 번 가는 도보. 단계는 꼭짓점마다 하나이고 OTP 거리는 100m 다.
func northWalk(directions ...string) Leg {
	leg := Leg{Mode: "WALK"}
	points := []geo.Point{{Latitude: 37.5, Longitude: 127.0}}
	for i, direction := range directions {
		leg.Steps = append(leg.Steps, Step{Direction: direction, DistanceMeters: 100,
			Latitude: points[i].Latitude, Longitude: 127.0})
		points = append(points, geo.Point{Latitude: points[i].Latitude + 0.001, Longitude: 127.0})
	}
	leg.Polyline = geo.EncodePolyline(points)
	return leg
}

func TestLegAddCrosswalkSteps(t *testing.T) {
	t.Run("step_split_at_crossing_keeps_total_distance", func(t *testing.T) {
		leg := northWalk("DEPART", "LEFT", "RIGHT")
		start := geo.Point{Latitude: 37.5015, Longitude: 127.0}
		leg.AddCrosswalkSteps([]crossing.Crossing{{Start: start, StartMeters: 166.8, EndMeters: 180}})
		if len(leg.Steps) != 4 {
			t.Fatalf("steps = %+v, want the second step split in two", leg.Steps)
		}
		turn, crosswalk := leg.Steps[1], leg.Steps[2]
		if turn.Direction != "LEFT" || turn.Crosswalk || turn.DistanceMeters < 49 || turn.DistanceMeters > 51 {
			t.Errorf("turn = %+v, want LEFT for about 50 m", turn)
		}
		if crosswalk.Direction != "CONTINUE" || !crosswalk.Crosswalk || crosswalk.Latitude != start.Latitude ||
			turn.DistanceMeters+crosswalk.DistanceMeters != 100 {
			t.Errorf("crosswalk = %+v, want CONTINUE at %v for the rest of 100 m", crosswalk, start)
		}
		if leg.Steps[3].Direction != "RIGHT" || leg.Steps[3].DistanceMeters != 100 {
			t.Errorf("last step = %+v, want RIGHT for 100 m", leg.Steps[3])
		}
	})

	t.Run("crosswalk_right_after_turn_on_long_north_walk_placed_after_turn", checkAddCrosswalkStepsRightAfterTurn)

	t.Run("bicycle_leg_steps_unchanged", func(t *testing.T) {
		leg := northWalk("DEPART")
		leg.Mode = "BICYCLE"
		leg.AddCrosswalkSteps([]crossing.Crossing{{StartMeters: 50, EndMeters: 60}})
		if len(leg.Steps) != 1 {
			t.Errorf("steps = %+v, want the single original step", leg.Steps)
		}
	})

	t.Run("uturn_after_crosswalk", checkAddCrosswalkStepsUturnAfterCrosswalk)
}

func checkAddCrosswalkStepsUturnAfterCrosswalk(t *testing.T) {
	cases := []struct {
		name        string
		startMeters float64 // 유턴 자리(약 111m)에서 OTP 거리로 약 28m, 32m 앞
		want        string
	}{
		{"within_30m_becomes_turn", 80, "RIGHT"},
		{"beyond_30m_kept", 76, "UTURN_RIGHT"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			leg := northWalk("DEPART", "UTURN_RIGHT")
			leg.AddCrosswalkSteps([]crossing.Crossing{{StartMeters: tc.startMeters, EndMeters: tc.startMeters + 15}})
			if len(leg.Steps) != 3 || leg.Steps[2].Direction != tc.want {
				t.Errorf("steps = %+v, want DEPART, crosswalk, %s", leg.Steps, tc.want)
			}
		})
	}
}

func checkAddCrosswalkStepsRightAfterTurn(t *testing.T) {
	start, corner := geo.Point{Latitude: 37.5, Longitude: 127.0}, geo.Point{Latitude: 37.5045, Longitude: 127.0}
	end := geo.Point{Latitude: 37.5045, Longitude: 127.0008}
	leg := Leg{Mode: "WALK", Polyline: geo.EncodePolyline([]geo.Point{start, corner, end}), Steps: []Step{
		{Direction: "DEPART", DistanceMeters: 500, Latitude: start.Latitude, Longitude: start.Longitude},
		{Direction: "RIGHT", DistanceMeters: 70, Latitude: corner.Latitude, Longitude: corner.Longitude}}}
	index := crossing.New([]crossing.Crosswalk{
		{Start: corner, End: geo.Point{Latitude: 37.5045, Longitude: 127.0001}, Signalized: true}},
		[]crossing.Segment{{{Latitude: 37.5043, Longitude: 127.00005}, {Latitude: 37.5047, Longitude: 127.00005}}})
	leg.AddCrosswalkSteps(index.Find(leg.Polyline))
	if len(leg.Steps) != 3 || leg.Steps[1].Direction != "RIGHT" || !leg.Steps[2].Crosswalk {
		t.Errorf("steps = %+v, want DEPART, RIGHT, crosswalk", leg.Steps)
	}
}

func TestLegAboveGround(t *testing.T) {
	t.Run("crossing_between_station_entry_and_exit_dropped", func(t *testing.T) {
		leg := northWalk("DEPART", "ENTER_STATION", "EXIT_STATION")
		kept := leg.AboveGround([]crossing.Crossing{{StartMeters: 50}, {StartMeters: 160}, {StartMeters: 280}})
		if len(kept) != 2 || kept[0].StartMeters != 50 || kept[1].StartMeters != 280 {
			t.Errorf("kept = %+v, want the crossings at 50 m and 280 m", kept)
		}
	})
}
