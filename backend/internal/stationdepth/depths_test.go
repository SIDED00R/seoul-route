package stationdepth

import (
	"slices"
	"testing"
)

func TestOf(t *testing.T) {
	cases := []struct {
		name     string
		station  string
		meters   []float64
		complete bool
	}{
		{"one_line_station_complete", "여의나루", []float64{35.98}, true},
		{"station_with_unlisted_lines_incomplete", "서울", []float64{11.85, 13.95}, false},
		{"elevated_platform_negative", "신대방", []float64{-18.38}, true},
		{"unlisted_station_no_depths", "운서", nil, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := Of(testCase.station)
			if !slices.Equal(got.Meters, testCase.meters) || got.Complete != testCase.complete {
				t.Errorf("Of(%q) = %v, want {%v %v}", testCase.station, got, testCase.meters, testCase.complete)
			}
		})
	}
}
