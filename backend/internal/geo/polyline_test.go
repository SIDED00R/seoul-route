package geo

import (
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
