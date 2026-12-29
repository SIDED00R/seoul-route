package build

import (
	"reflect"
	"testing"
)

func TestBusStopClock(t *testing.T) {
	// API 는 통과시각이 없으면 ":" 를 준다. 자정(24:00)으로 읽으면 막차가 30분 당겨진다.
	t.Run("colon_only_last_time_ignored", func(t *testing.T) {
		busRoute := sampleRoute()
		busRoute.Stops[0].LastTime = ":"
		out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
		if got, want := zipText(t, out, "frequencies.txt"), sampleFrequencies; got != want {
			t.Errorf("frequencies = %q, want %q", got, want)
		}
	})
}

func TestBusNoBoarding(t *testing.T) {
	t.Run("virtual_and_non_stop_marked_names_cannot_board", func(t *testing.T) {
		busRoute := sampleRoute()
		busRoute.Stops[0].Name, busRoute.Stops[0].Number = "가상현실체험관", "01234"
		busRoute.Stops[1].Name = "숭례문(가상)"
		busRoute.Stops[2].Name = "부천IC출입(미정차)"
		out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
		want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:01:14,00:01:14,BS_106000100,2,,1,1
B_100100047_T,00:03:32,00:03:32,BS_106000097,3,,1,1
`
		if got := zipText(t, out, "stop_times.txt"); got != want {
			t.Errorf("stop_times = %q, want %q", got, want)
		}
	})
	t.Run("non_stop_marked_number_cannot_board", func(t *testing.T) {
		busRoute := sampleRoute()
		busRoute.Stops[1].Name, busRoute.Stops[1].Number = "북인천IC", "미정차"
		out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
		want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:01:14,00:01:14,BS_106000100,2,,1,1
B_100100047_T,00:03:32,00:03:32,BS_106000097,3,,,
`
		if got := zipText(t, out, "stop_times.txt"); got != want {
			t.Errorf("stop_times = %q, want %q", got, want)
		}
	})
}

// 모델 시각: 첫차 04:10, 막차 24:30(00:30), 정류장 누적 A 0·B 74·C 212초. 정류장별 값은 "HH:MM".
func TestBusWindow(t *testing.T) {
	// C 의 실제 첫차 04:20 은 모델(04:13:32)보다 388초 늦고, 막차 00:31 은 모델(24:33:32)보다 152초 이르다.
	t.Run("late_first_and_early_last_narrow_window", checkBusWindowLateFirstAndEarlyLastNarrowWindow)
	// 막차 차이 −600·−134·−92초의 중앙값 −134초만큼 당긴다(가장 이른 −600초가 아니다).
	t.Run("end_moved_by_median_of_stop_differences", checkBusWindowEndMovedByMedianOfStopDifferences)
	// 실제 값끼리 역행해도(B 00:35, C 00:31) 차이 +226·−152초의 중앙값은 위쪽(+226)이고, 늦은 막차로 끝을 늘리지 않는다.
	t.Run("even_count_upper_median_later_keeps_end", checkBusWindowEvenCountUpperMedianLaterKeepsEnd)
	// 노선 첫차 전 가상 버스를 만들지 않는다.
	t.Run("early_first_keeps_start", checkBusWindowEarlyFirstKeepsStart)
	t.Run("difference_over_3h_ignored_as_bad_data", checkBusWindowDifferenceOverThreeHoursIgnoredAsBadData)
	// 실제 막차(C 22:03)가 첫차 시간대보다 이르면 그 방향은 trip·정류장 없이 빠지고, 유일한 방향이라 노선도 제외된다.
	t.Run("no_window_left_drops_route", checkBusWindowNoWindowLeftDropsRoute)
}

func checkBusWindowLateFirstAndEarlyLastNarrowWindow(t *testing.T) {
	busRoute := sampleRoute()
	busRoute.Stops[2].BeginTime, busRoute.Stops[2].LastTime = "04:20", "00:31"
	out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
	want := `trip_id,start_time,end_time,headway_secs,exact_times
B_100100047_T,04:16:28,24:27:28,360,1
`
	if got := zipText(t, out, "frequencies.txt"); got != want {
		t.Errorf("frequencies = %q, want %q", got, want)
	}
}

func checkBusWindowEndMovedByMedianOfStopDifferences(t *testing.T) {
	busRoute := sampleRoute()
	busRoute.Stops[0].LastTime, busRoute.Stops[1].LastTime, busRoute.Stops[2].LastTime = "00:20", "00:29", "00:32"
	out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
	want := `trip_id,start_time,end_time,headway_secs,exact_times
B_100100047_T,04:10:00,24:27:46,360,1
`
	if got := zipText(t, out, "frequencies.txt"); got != want {
		t.Errorf("frequencies = %q, want %q", got, want)
	}
}

func checkBusWindowEvenCountUpperMedianLaterKeepsEnd(t *testing.T) {
	busRoute := sampleRoute()
	busRoute.Stops[1].LastTime, busRoute.Stops[2].LastTime = "00:35", "00:31"
	out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
	if got, want := zipText(t, out, "frequencies.txt"), sampleFrequencies; got != want {
		t.Errorf("frequencies = %q, want %q", got, want)
	}
}

func checkBusWindowEarlyFirstKeepsStart(t *testing.T) {
	busRoute := sampleRoute()
	busRoute.Stops[2].BeginTime = "04:11"
	out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
	if got, want := zipText(t, out, "frequencies.txt"), sampleFrequencies; got != want {
		t.Errorf("frequencies = %q, want %q", got, want)
	}
}

func checkBusWindowDifferenceOverThreeHoursIgnoredAsBadData(t *testing.T) {
	busRoute := sampleRoute()
	busRoute.Stops[2].BeginTime, busRoute.Stops[2].LastTime = "09:00", "19:00"
	out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
	if got, want := zipText(t, out, "frequencies.txt"), sampleFrequencies; got != want {
		t.Errorf("frequencies = %q, want %q", got, want)
	}
}

func checkBusWindowNoWindowLeftDropsRoute(t *testing.T) {
	busRoute := sampleRoute()
	busRoute.Route.FirstBus, busRoute.Route.LastBus = "20260912220000", "20260912223000"
	busRoute.Stops[2].LastTime = "22:03"
	out, _ := buildZip(t, inputs{buses: []BusRoute{busRoute}})
	got := []string{zipText(t, out, "routes.txt"), zipText(t, out, "trips.txt"), zipText(t, out, "stop_times.txt"),
		zipText(t, out, "frequencies.txt"), zipText(t, out, "stops.txt")}
	want := []string{emptyRoutes, emptyTrips, emptyStopTimes, emptyFrequencies, emptyStops}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("routes, trips, stop_times, frequencies, stops = %q, want %q", got, want)
	}
}
