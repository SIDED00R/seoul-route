package build

import (
	"archive/zip"
	"path/filepath"
	"strings"
	"testing"
)

func TestBusSectionKmh(t *testing.T) {
	cases := []struct {
		spd, routeType string
		kmh            float64
		slow, capped   bool
	}{
		{"", "3", FallbackSpeedKmh, false, false},       // 결측
		{"0", "3", FallbackSpeedKmh, false, false},      // 결측
		{"3", "4", FallbackSpeedKmh, true, false},       // 5km/h 미만
		{"40", "3", 40, false, false},                   // 그대로
		{"60", "3", 60, false, false},                   // 상한과 같으면 그대로
		{"133", "3", MaxCitySectSpeedKmh, false, true},  // 간선 — 142번 한남대교 구간
		{"133", "2", MaxCitySectSpeedKmh, false, true},  // 마을
		{"133", "4", MaxCitySectSpeedKmh, false, true},  // 지선
		{"133", "5", MaxCitySectSpeedKmh, false, true},  // 순환
		{"133", "15", MaxCitySectSpeedKmh, false, true}, // 심야
		{"133", "10", MaxCitySectSpeedKmh, false, true}, // 관광
		{"133", "", MaxCitySectSpeedKmh, false, true},   // 종류 모름
		{" 133 ", " 6 ", MaxExpressSectSpeedKmh, false, true},
		{"75", "6", 75, false, false}, // 광역은 80 까지
		{"80", "6", 80, false, false}, // 상한과 같으면 그대로
		{"133", "6", MaxExpressSectSpeedKmh, false, true},
		{"133", "1", MaxExpressSectSpeedKmh, false, true}, // 공항
		{"133", "7", MaxExpressSectSpeedKmh, false, true}, // 인천
		{"133", "8", MaxExpressSectSpeedKmh, false, true}, // 경기
	}
	for _, c := range cases {
		kmh, slow, capped := busSectionKmh(c.spd, c.routeType)
		if kmh != c.kmh || slow != c.slow || capped != c.capped {
			t.Errorf("busSectionKmh(%q, %q) = %v,%v,%v want %v,%v,%v", c.spd, c.routeType, kmh, slow, capped,
				c.kmh, c.slow, c.capped)
		}
	}
}

// 간선 구간속도 133km/h 는 60km/h 로 계산하고 보고서에 센다(Build → zip → stop_times).
func TestBuildCapsFastSection(t *testing.T) {
	b := sampleRoute()
	b.Stops[1].SectSpd = "133" // 360m@60km/h = 22s + 정차 38 = 60
	out := filepath.Join(t.TempDir(), "g.zip")
	rep, err := Build(out, []BusRoute{b}, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 500m@18km/h(결측 폴백) = 100s + 정차 38 = 138 → 누적 198
	if rep.NBusCappedSections != 1 || rep.Routes[0].CappedSections != 1 || rep.Routes[0].TravelSec != 198 {
		t.Fatalf("capped=%d route=%+v", rep.NBusCappedSections, rep.Routes[0])
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var got []string
	for _, row := range readTable(t, zr, "stop_times.txt")[1:] {
		if row[0] == "B_100100047_T" {
			got = append(got, row[1])
		}
	}
	if strings.Join(got, ",") != "00:00:00,00:01:00,00:03:18" {
		t.Fatalf("stop_times=%v", got)
	}
}
