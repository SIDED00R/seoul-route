package build

import (
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

func TestAddBusRoute(t *testing.T) {
	// 방향마다 배차 trip 하나뿐이다. 막차는 frequencies 의 end_time 으로만 표현하고 절대시각 막차 trip(_LAST)은 만들지
	// 않는다(OTP 2.10 은 frequencies 가 있는 패턴의 시각표 trip 을 경로 탐색에 쓰지 않는다).
	t.Run("route_without_turnaround_writes_one_frequency_trip", checkAddBusRouteWithoutTurnaroundWritesOneFrequencyTrip)
	// 회차 지점(transYn=Y)에서 상행·하행 trip 으로 나뉜다. 하행 frequencies 는 회차지 도착 시각만큼 늦게 시작하고,
	// 하행 stop_times 는 회차지 0초 기준.
	t.Run("turnaround_stop_splits_directions_and_delays_return_frequency", checkAddBusRouteTurnaroundSplitsDirections)
	// 서울 bbox 밖 정류장은 기록하지 않되 그 구간 주행시간은 누적된다.
	t.Run("middle_stop_outside_bounding_box_dropped_keeping_cumulative_time", checkAddBusRouteMiddleStopOutsideDropped)
	// 방향의 첫 정류장이 밖이면 배차 기준은 첫 안쪽 정류장: OTP 가 배차 trip 의 첫 stop_time 을 0 으로 정규화하므로
	// frequencies 시작을 그만큼(첫차+74초) 늦추고 상대시각은 0 부터 시작해야 한다.
	t.Run("first_stop_outside_bounding_box_delays_frequency_window", checkAddBusRouteFirstStopOutsideDelaysFrequency)
	// 안쪽 정류장이 2개 미만인 방향은 빼고, 전 방향이 빠지면 trip 없는 route 행도 남기지 않는다.
	t.Run("one_stop_inside_bounding_box_drops_route", checkAddBusRouteOneStopInsideDropsRoute)
	t.Run("blank_headway_skips_route", checkAddBusRouteBlankHeadwaySkipsRoute)
}

func checkAddBusRouteWithoutTurnaroundWritesOneFrequencyTrip(t *testing.T) {
	out, report := buildZip(t, inputs{buses: []BusRoute{sampleRoute()}})
	if report.BusRouteCount != 1 || report.BusStopCount != 3 || report.Routes[0].TravelSeconds != 212 {
		t.Errorf("BusRouteCount, BusStopCount, TravelSeconds =%d, %d, %d, want 1, 3, 212",
			report.BusRouteCount, report.BusStopCount, report.Routes[0].TravelSeconds)
	}
	// 헤더 이름 route_color·route_text_color 는 서버 routestyle 이 키로 읽는다.
	routes := `route_id,agency_id,route_short_name,route_long_name,route_type,route_color,route_text_color
B_100100047,A_SEOULBUS,271,용마문화복지센터 ~ 월드컵파크7단지,3,0068B7,FFFFFF
`
	trips := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
B_100100047,ALL,B_100100047_T,월드컵파크7단지,0,,
`
	stops := `stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station
BS_106000097,C,37.592,127.098,,
BS_106000100,B,37.589,127.096,,
BS_106000101,A,37.586,127.095,,
`
	got := []string{zipText(t, out, "routes.txt"), zipText(t, out, "trips.txt"), zipText(t, out, "stop_times.txt"),
		zipText(t, out, "frequencies.txt"), zipText(t, out, "stops.txt")}
	want := []string{routes, trips, sampleStopTimes, sampleFrequencies, stops}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("routes, trips, stop_times, frequencies, stops = %q, want %q", got, want)
	}
}

func checkAddBusRouteTurnaroundSplitsDirections(t *testing.T) {
	bus := sampleRoute()
	// C→D 36+38 = 74 → 누적 286
	bus.Stops = append(bus.Stops, seoulbus.Stop{Sequence: "4", StationID: "106000090", Name: "D", Longitude: "127.099",
		Latitude: "37.594", SectionDistance: "360", SectionSpeed: "36"})
	bus.Stops[2].TurnaroundFlag = "Y" // C 가 회차
	out, report := buildZip(t, inputs{buses: []BusRoute{bus}})
	if report.Routes[0].TravelSeconds != 286 || report.Routes[0].DroppedDirections != 0 {
		t.Errorf("TravelSeconds, DroppedDirections =%d, %d, want 286, 0", report.Routes[0].TravelSeconds,
			report.Routes[0].DroppedDirections)
	}
	trips := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
B_100100047,ALL,B_100100047_T0,C,0,,
B_100100047,ALL,B_100100047_T1,월드컵파크7단지,1,,
`
	// 하행 배차 시작은 첫차 + 회차지 도착 212초.
	frequencies := `trip_id,start_time,end_time,headway_secs,exact_times
B_100100047_T0,04:10:00,24:30:00,360,1
B_100100047_T1,04:13:32,24:33:32,360,1
`
	stopTimes := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T0,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T0,00:01:14,00:01:14,BS_106000100,2,,,
B_100100047_T0,00:03:32,00:03:32,BS_106000097,3,,,
B_100100047_T1,00:00:00,00:00:00,BS_106000097,3,,,
B_100100047_T1,00:01:14,00:01:14,BS_106000090,4,,,
`
	got := []string{zipText(t, out, "trips.txt"), zipText(t, out, "frequencies.txt"), zipText(t, out, "stop_times.txt")}
	if want := []string{trips, frequencies, stopTimes}; !reflect.DeepEqual(got, want) {
		t.Errorf("trips, frequencies, stop_times = %q, want %q", got, want)
	}
}

func checkAddBusRouteMiddleStopOutsideDropped(t *testing.T) {
	bus := sampleRoute()
	bus.Stops[1].Longitude = "127.300" // B 가 경기(bbox 밖)
	out, report := buildZip(t, inputs{buses: []BusRoute{bus}})
	if report.BusStopCount != 2 || report.Routes[0].TravelSeconds != 212 {
		t.Errorf("BusStopCount, TravelSeconds =%d, %d, want 2, 212", report.BusStopCount,
			report.Routes[0].TravelSeconds)
	}
	want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:03:32,00:03:32,BS_106000097,3,,,
`
	if got := zipText(t, out, "stop_times.txt"); got != want {
		t.Errorf("stop_times = %q, want %q", got, want)
	}
}

func checkAddBusRouteFirstStopOutsideDelaysFrequency(t *testing.T) {
	bus := sampleRoute()
	bus.Stops[0].Longitude = "127.300" // A 가 밖, B·C 안
	out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
	frequencies := `trip_id,start_time,end_time,headway_secs,exact_times
B_100100047_T,04:11:14,24:31:14,360,1
`
	stopTimes := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000100,2,,,
B_100100047_T,00:02:18,00:02:18,BS_106000097,3,,,
`
	got := []string{zipText(t, out, "frequencies.txt"), zipText(t, out, "stop_times.txt")}
	if want := []string{frequencies, stopTimes}; !reflect.DeepEqual(got, want) {
		t.Errorf("frequencies, stop_times = %q, want %q", got, want)
	}
}

func checkAddBusRouteOneStopInsideDropsRoute(t *testing.T) {
	bus := sampleRoute()
	bus.Stops[1].Longitude, bus.Stops[2].Longitude = "127.300", "127.300"
	out, report := buildZip(t, inputs{buses: []BusRoute{bus}})
	if report.Routes[0].DroppedDirections != 1 || report.Routes[0].Skipped == "" || report.BusRouteCount != 0 {
		t.Errorf("DroppedDirections, Skipped, BusRouteCount = %d, %q, %d, want 1, skipped, 0",
			report.Routes[0].DroppedDirections, report.Routes[0].Skipped, report.BusRouteCount)
	}
	if got := zipText(t, out, "routes.txt"); got != emptyRoutes {
		t.Errorf("routes = %q, want header only", got)
	}
}

func checkAddBusRouteBlankHeadwaySkipsRoute(t *testing.T) {
	busRoute := sampleRoute()
	busRoute.Route.TermMinutes = " "
	out, report := buildZip(t, inputs{buses: []BusRoute{busRoute}})
	if report.BusRouteCount != 0 || report.Routes[0].Skipped == "" {
		t.Errorf("BusRouteCount, Skipped = %d, %q, want 0, skipped", report.BusRouteCount, report.Routes[0].Skipped)
	}
	if got := zipText(t, out, "frequencies.txt"); got != emptyFrequencies {
		t.Errorf("frequencies = %q, want header only", got)
	}
}

// 정차시간은 노선유형별: 간선 38(TestAddBusRoute), 지선·미측정 유형 30, 마을·광역·공항 0.
func TestDwellSeconds(t *testing.T) {
	t.Run("branch_route_dwells_30s_per_stop", func(t *testing.T) {
		bus := sampleRoute()
		bus.Route.Type = "4"
		out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
		want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:01:06,00:01:06,BS_106000100,2,,,
B_100100047_T,00:03:16,00:03:16,BS_106000097,3,,,
`
		if got := zipText(t, out, "stop_times.txt"); got != want {
			t.Errorf("stop_times = %q, want %q", got, want)
		}
	})
	t.Run("village_route_does_not_dwell", func(t *testing.T) {
		bus := sampleRoute()
		bus.Route.Type = "2"
		out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
		want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:00:36,00:00:36,BS_106000100,2,,,
B_100100047_T,00:02:16,00:02:16,BS_106000097,3,,,
`
		if got := zipText(t, out, "stop_times.txt"); got != want {
			t.Errorf("stop_times = %q, want %q", got, want)
		}
	})
}
