package build

import "testing"

func TestBusSectionSpeedKilometersPerHour(t *testing.T) {
	// A→B 3km/h 는 MinSectionSpeedKilometersPerHour 미만이라 폴백 18km/h: 360m 72초 + 정차 38 = 110.
	// B→C 5km/h 는 그대로: 500m 360초 + 38.
	t.Run("speed_below_minimum_uses_fallback_minimum_kept", checkBusSectionSpeedBelowMinimumUsesFallback)
	// 간선 133km/h(142번 한남대교 구간)는 60km/h 로: 360m 22초 + 정차 38 = 60.
	t.Run("city_route_speed_over_cap_clamped_to_60", checkBusSectionSpeedCityRouteClampedTo60KilometersPerHour)
	// 광역(6)은 80km/h 까지: 360m 16초(정차 0). 값·유형의 공백은 무시한다.
	t.Run("express_route_speed_over_cap_clamped_to_80", checkBusSectionSpeedExpressRouteClampedTo80KilometersPerHour)
}

func checkBusSectionSpeedBelowMinimumUsesFallback(t *testing.T) {
	bus := sampleRoute()
	bus.Stops[1].SectionSpeed = "3"
	bus.Stops[2].SectionSpeed = "5"
	out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
	want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:01:50,00:01:50,BS_106000100,2,,,
B_100100047_T,00:08:28,00:08:28,BS_106000097,3,,,
`
	if got := zipText(t, out, "stop_times.txt"); got != want {
		t.Errorf("stop_times = %q, want %q", got, want)
	}
}

func checkBusSectionSpeedCityRouteClampedTo60KilometersPerHour(t *testing.T) {
	bus := sampleRoute()
	bus.Stops[1].SectionSpeed = "133"
	out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
	want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:01:00,00:01:00,BS_106000100,2,,,
B_100100047_T,00:03:18,00:03:18,BS_106000097,3,,,
`
	if got := zipText(t, out, "stop_times.txt"); got != want {
		t.Errorf("stop_times = %q, want %q", got, want)
	}
}

func checkBusSectionSpeedExpressRouteClampedTo80KilometersPerHour(t *testing.T) {
	bus := sampleRoute()
	bus.Route.Type = " 6 "
	bus.Stops[1].SectionSpeed = " 133 "
	out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
	want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:00:16,00:00:16,BS_106000100,2,,,
B_100100047_T,00:01:56,00:01:56,BS_106000097,3,,,
`
	if got := zipText(t, out, "stop_times.txt"); got != want {
		t.Errorf("stop_times = %q, want %q", got, want)
	}
}
