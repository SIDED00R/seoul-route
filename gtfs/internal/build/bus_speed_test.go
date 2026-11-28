package build

import "testing"

func TestBusSectionKmh(t *testing.T) {
	cases := []struct {
		spd, routeType string
		kmh            float64
		slow, capped   bool
	}{
		{"", "3", FallbackSpeedKmh, false, false},      // 결측
		{"0", "3", FallbackSpeedKmh, false, false},     // 결측
		{"3", "4", FallbackSpeedKmh, true, false},      // 5km/h 미만
		{"40", "3", 40, false, false},                  // 그대로
		{"60", "3", 60, false, false},                  // 상한과 같으면 그대로
		{"133", "3", MaxCitySectSpeedKmh, false, true}, // 간선 — 142번 한남대교 구간
		{"133", "2", MaxCitySectSpeedKmh, false, true}, // 마을
		{"133", "4", MaxCitySectSpeedKmh, false, true}, // 지선
		{"133", "5", MaxCitySectSpeedKmh, false, true}, // 순환
		{"75", "6", 75, false, false},                  // 광역은 80 까지
		{"133", "6", MaxExpressSectSpeedKmh, false, true},
		{"133", "8", MaxExpressSectSpeedKmh, false, true}, // 경기
		{"133", "", MaxExpressSectSpeedKmh, false, true},  // 종류 모름
	}
	for _, c := range cases {
		kmh, slow, capped := busSectionKmh(c.spd, c.routeType)
		if kmh != c.kmh || slow != c.slow || capped != c.capped {
			t.Errorf("busSectionKmh(%q, %q) = %v,%v,%v want %v,%v,%v", c.spd, c.routeType, kmh, slow, capped,
				c.kmh, c.slow, c.capped)
		}
	}
}
