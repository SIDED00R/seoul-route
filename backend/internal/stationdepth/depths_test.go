package stationdepth

import (
	"slices"
	"testing"
)

func TestOf(t *testing.T) {
	cases := []struct {
		name    string
		station string
		want    Depths
	}{
		{"all_depths_known", "여의나루", Depths{Meters: []float64{35.98}}},
		{"rail_depth_converted_to_platform_depth", "까치울", Depths{Meters: []float64{16.9}}},
		{"elevated_platform_negative", "신대방", Depths{Meters: []float64{-18.38}}},
		{"unknown_underground_only", "선릉", Depths{Meters: []float64{11.95}, UnknownUnderground: true}},
		{"unknown_surface_only", "영등포", Depths{UnknownSurface: true}},
		{"unknown_underground_and_surface", "서울",
			Depths{Meters: []float64{11.85, 13.95}, UnknownUnderground: true, UnknownSurface: true}},
		{"unlisted_station_unknown", "없는역", Depths{UnknownUnderground: true, UnknownSurface: true}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := Of(testCase.station)
			if !slices.Equal(got.Meters, testCase.want.Meters) ||
				got.UnknownUnderground != testCase.want.UnknownUnderground ||
				got.UnknownSurface != testCase.want.UnknownSurface {
				t.Errorf("Of(%q) = %+v, want %+v", testCase.station, got, testCase.want)
			}
		})
	}
}
