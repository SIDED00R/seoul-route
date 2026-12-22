package build

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// 상행은 127.0000 길만, 하행은 회차 지점에서 127.0002 길로 건너가 내려온다.
const busShapeLoopShapes = `shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence,shape_dist_traveled
BSH_100100047_0,37.501000,127.000000,1,0.00
BSH_100100047_0,37.502000,127.000000,2,111.19
BSH_100100047_0,37.503000,127.000000,3,222.39
BSH_100100047_0,37.504000,127.000000,4,333.58
BSH_100100047_0,37.505000,127.000000,5,444.78
BSH_100100047_0,37.506000,127.000000,6,555.97
BSH_100100047_0,37.507000,127.000000,7,667.17
BSH_100100047_0,37.508000,127.000000,8,778.36
BSH_100100047_0,37.509000,127.000000,9,889.56
BSH_100100047_0,37.509500,127.000000,10,945.16
BSH_100100047_1,37.509500,127.000000,1,0.00
BSH_100100047_1,37.510000,127.000000,2,55.60
BSH_100100047_1,37.510000,127.000200,3,73.24
BSH_100100047_1,37.509000,127.000200,4,184.43
BSH_100100047_1,37.508000,127.000200,5,295.63
BSH_100100047_1,37.507000,127.000200,6,406.82
BSH_100100047_1,37.506000,127.000200,7,518.02
BSH_100100047_1,37.505000,127.000200,8,629.21
BSH_100100047_1,37.504000,127.000200,9,740.41
BSH_100100047_1,37.503000,127.000200,10,851.60
BSH_100100047_1,37.502000,127.000200,11,962.80
BSH_100100047_1,37.501000,127.000200,12,1073.99
`

// 기점 좌표에서 시작해 경로로 들어가고, 가운데 정류장은 들렀다 돌아오며, 종점 좌표에서 끝난다.
const busShapeOffPathShapes = `shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence,shape_dist_traveled
BSH_100100047_0,37.501000,126.997200,1,0.00
BSH_100100047_0,37.501000,127.000000,2,247.00
BSH_100100047_0,37.502000,127.000000,3,358.20
BSH_100100047_0,37.503000,127.000000,4,469.39
BSH_100100047_0,37.504000,127.000000,5,580.59
BSH_100100047_0,37.505000,127.000000,6,691.78
BSH_100100047_0,37.505000,126.998300,7,841.74
BSH_100100047_0,37.505000,127.000000,8,991.70
BSH_100100047_0,37.506000,127.000000,9,1102.90
BSH_100100047_0,37.507000,127.000000,10,1214.09
BSH_100100047_0,37.508000,127.000000,11,1325.29
BSH_100100047_0,37.509000,127.000000,12,1436.48
BSH_100100047_0,37.509500,127.000000,13,1492.08
BSH_100100047_0,37.510000,127.000000,14,1547.68
BSH_100100047_0,37.510000,127.000200,15,1565.32
BSH_100100047_0,37.509000,127.000200,16,1676.51
BSH_100100047_0,37.508000,127.000200,17,1787.71
BSH_100100047_0,37.507000,127.000200,18,1898.90
BSH_100100047_0,37.506000,127.000200,19,2010.10
BSH_100100047_0,37.505000,127.000200,20,2121.29
BSH_100100047_0,37.504000,127.000200,21,2232.49
BSH_100100047_0,37.503000,127.000200,22,2343.68
BSH_100100047_0,37.502000,127.000200,23,2454.88
BSH_100100047_0,37.501000,127.000200,24,2566.07
BSH_100100047_0,37.501000,127.003000,25,2813.07
`

var straightPath = []seoulbus.PathPoint{
	{No: "1", Latitude: "37.500", Longitude: "127.0"},
	{No: "2", Latitude: "37.501", Longitude: "127.0"},
	{No: "3", Latitude: "37.502", Longitude: "127.0"},
	{No: "4", Latitude: "37.503", Longitude: "127.0"},
}

// 왕복 노선: 경도 127.0000 을 따라 북쪽으로 1.1km 올라갔다가 동쪽으로 18m 옆(127.0002) 길로 되돌아온다.
func loopPath() []seoulbus.PathPoint {
	var out []seoulbus.PathPoint
	add := func(latitude, longitude float64) {
		out = append(out, seoulbus.PathPoint{No: fmt.Sprint(len(out) + 1), Latitude: fmt.Sprintf("%.6f", latitude),
			Longitude: fmt.Sprintf("%.6f", longitude)})
	}
	for i := 0; i <= 10; i++ {
		add(37.500+float64(i)*0.001, 127.0000)
	}
	for i := 10; i >= 0; i-- {
		add(37.500+float64(i)*0.001, 127.0002)
	}
	return out
}

func busStop(sequence int, latitude, longitude float64, section int, turn bool) seoulbus.Stop {
	flag := "N"
	if turn {
		flag = "Y"
	}
	return seoulbus.Stop{Sequence: fmt.Sprint(sequence), StationID: fmt.Sprint(1000 + sequence),
		Name: fmt.Sprint("S", sequence), Latitude: fmt.Sprintf("%.6f", latitude), Longitude: fmt.Sprintf("%.6f", longitude),
		SectionDistance: fmt.Sprint(section), SectionSpeed: "20", TurnaroundFlag: flag}
}

// 올라가는 길의 정류장 S2 는 되돌아오는 길에 더 가깝게 찍혀 있다(4m 대 13m). S3 에서 회차한다.
func loopStops() []seoulbus.Stop {
	return []seoulbus.Stop{
		busStop(1, 37.501, 126.9999, 0, false),
		busStop(2, 37.505, 127.00015, 445, false),
		busStop(3, 37.5095, 126.9999, 500, true),
		busStop(4, 37.505, 127.0003, 520, false),
		busStop(5, 37.501, 127.0003, 445, false),
	}
}

// loopRoute 는 loopStops·loopPath 노선이다. turn 이 false 면 S3 에서 회차하지 않아 한 방향이다.
func loopRoute(turn bool, edit func(stops []seoulbus.Stop)) BusRoute {
	bus := sampleRoute()
	bus.Stops = loopStops()
	bus.Stops[2] = busStop(3, 37.5095, 126.9999, 500, turn)
	edit(bus.Stops)
	bus.Path = loopPath()
	return bus
}

func TestBusShape(t *testing.T) {
	// 방향마다 자기 쪽 길만 따라가는 shape 가 생기고, 정류장 거리는 그 shape 를 따라 잰 값이다.
	t.Run("loop_route_gets_shape_per_direction_on_own_side", checkBusShapeLoopRouteGetsShapePerDirection)
	t.Run("no_route_path_writes_no_shapes", checkBusShapeNoRoutePathWritesNoShapes)
	// OTP 는 shape_dist_traveled 자리가 정류장에서 150m 넘게 떨어지면 그 trip 을 직선으로 되돌린다. 어긋난 정류장(기점
	// 서쪽 250m·가운데 서쪽 150m·종점 동쪽 250m)도 경로선이 그 좌표를 지난다.
	t.Run("off_path_stops_visited_by_shape", checkBusShapeOffPathStopsVisitedByShape)
	// 어긋난 가운데 정류장이 1개를 넘거나, 어느 정류장이든 300m 보다 멀거나, 붙은 자리가 앞으로 나아가지 않으면 shape 없이 둔다.
	cases := []struct {
		name string
		edit func(stops []seoulbus.Stop)
	}{
		{"two_middle_stops_150m_off_writes_no_shape", func(stops []seoulbus.Stop) {
			stops[1] = busStop(2, 37.505, 126.9983, 445, false)
			stops[3] = busStop(4, 37.505, 127.0019, 520, false)
		}},
		{
			"first_stop_400m_off_writes_no_shape",
			func(stops []seoulbus.Stop) { stops[0] = busStop(1, 37.501, 126.9955, 0, false) },
		},
		{"same_position_twice_writes_no_shape", func(stops []seoulbus.Stop) { stops[1] = stops[0] }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			out, _ := buildZip(t, inputs{buses: []BusRoute{loopRoute(false, testCase.edit)}})
			want := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
B_100100047,ALL,B_100100047_T,월드컵파크7단지,0,,
`
			if got := zipText(t, out, "trips.txt"); got != want {
				t.Errorf("trips = %q, want %q", got, want)
			}
			if got := zipNames(t, out); !reflect.DeepEqual(got, busOnlyFiles) {
				t.Errorf("zip files = %q, want %q", got, busOnlyFiles)
			}
		})
	}
}

func checkBusShapeLoopRouteGetsShapePerDirection(t *testing.T) {
	out, _ := buildZip(t, inputs{buses: []BusRoute{loopRoute(true, func([]seoulbus.Stop) {})}})
	trips := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
B_100100047,ALL,B_100100047_T0,S3,0,BSH_100100047_0,
B_100100047,ALL,B_100100047_T1,월드컵파크7단지,1,BSH_100100047_1,
`
	stopTimes := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T0,00:00:00,00:00:00,BS_1001,1,0.00,,
B_100100047_T0,00:01:58,00:01:58,BS_1002,2,444.78,,
B_100100047_T0,00:04:06,00:04:06,BS_1003,3,945.16,,
B_100100047_T1,00:00:00,00:00:00,BS_1003,3,0.00,,
B_100100047_T1,00:02:12,00:02:12,BS_1004,4,629.21,,
B_100100047_T1,00:04:10,00:04:10,BS_1005,5,1073.99,,
`
	got := []string{zipText(t, out, "trips.txt"), zipText(t, out, "stop_times.txt"), zipText(t, out, "shapes.txt")}
	if want := []string{trips, stopTimes, busShapeLoopShapes}; !reflect.DeepEqual(got, want) {
		t.Errorf("trips, stop_times, shapes = %q, want %q", got, want)
	}
}

func checkBusShapeNoRoutePathWritesNoShapes(t *testing.T) {
	bus := loopRoute(true, func([]seoulbus.Stop) {})
	bus.Path = nil
	out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
	want := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
B_100100047,ALL,B_100100047_T0,S3,0,,
B_100100047,ALL,B_100100047_T1,월드컵파크7단지,1,,
`
	if got := zipText(t, out, "trips.txt"); got != want {
		t.Errorf("trips = %q, want %q", got, want)
	}
	if got := zipNames(t, out); !reflect.DeepEqual(got, busOnlyFiles) {
		t.Errorf("zip files = %q, want %q", got, busOnlyFiles)
	}
}

func checkBusShapeOffPathStopsVisitedByShape(t *testing.T) {
	bus := loopRoute(false, func(stops []seoulbus.Stop) {
		stops[0] = busStop(1, 37.501, 126.9972, 0, false)
		stops[1] = busStop(2, 37.505, 126.9983, 445, false)
		stops[4] = busStop(5, 37.501, 127.0030, 445, false)
	})
	out, _ := buildZip(t, inputs{buses: []BusRoute{bus}})
	stopTimes := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_1001,1,0.00,,
B_100100047_T,00:01:58,00:01:58,BS_1002,2,841.74,,
B_100100047_T,00:04:06,00:04:06,BS_1003,3,1492.08,,
B_100100047_T,00:06:18,00:06:18,BS_1004,4,2121.29,,
B_100100047_T,00:08:16,00:08:16,BS_1005,5,2813.07,,
`
	got := []string{zipText(t, out, "stop_times.txt"), zipText(t, out, "shapes.txt")}
	if want := []string{stopTimes, busShapeOffPathShapes}; !reflect.DeepEqual(got, want) {
		t.Errorf("stop_times, shapes = %q, want %q", got, want)
	}
}

// straightRoute 는 경도 127.0 을 따라 북쪽으로 37.500~37.503 을 가는 경로 위 두 정류장 노선이다.
func straightRoute(lastLatitude string, path []seoulbus.PathPoint) BusRoute {
	bus := sampleRoute()
	bus.Stops = []seoulbus.Stop{busStop(1, 37.500, 127.0, 0, false),
		{
			Sequence:        "2",
			StationID:       "1002",
			Name:            "S2",
			Latitude:        lastLatitude,
			Longitude:       "127.0",
			SectionDistance: "250",
			SectionSpeed:    "20",
		}}
	bus.Path = path
	return bus
}

func TestShapeRows(t *testing.T) {
	// 마지막 정류장이 꼭짓점 37.502 에서 4cm 지난 자리라 소수 6자리로 같은 점이 된다. 빠지는 점 대신 남는 점이 그 거리
	// (= 정류장의 shape_dist_traveled)를 가져야 shape 길이가 정류장 거리보다 짧지 않다.
	t.Run("last_stop_on_repeated_point_keeps_shape_length", func(t *testing.T) {
		out, _ := buildZip(t, inputs{buses: []BusRoute{straightRoute("37.5020004", straightPath)}})
		stopTimes := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_1001,1,0.00,,
B_100100047_T,00:01:23,00:01:23,BS_1002,2,222.43,,
`
		shapes := `shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence,shape_dist_traveled
BSH_100100047_0,37.500000,127.000000,1,0.00
BSH_100100047_0,37.501000,127.000000,2,111.19
BSH_100100047_0,37.502000,127.000000,3,222.43
`
		got := []string{zipText(t, out, "stop_times.txt"), zipText(t, out, "shapes.txt")}
		if want := []string{stopTimes, shapes}; !reflect.DeepEqual(got, want) {
			t.Errorf("stop_times, shapes = %q, want %q", got, want)
		}
	})
}

// gpsX 에 TM 좌표가 오는 노선이 있다 — 경위도 범위 밖은 버린다.
func TestBusPathPoints(t *testing.T) {
	// 첫 정류장보다 앞에 있는 점은 shape 에 안 들어가 보이지 않으므로 정류장 사이에 둔다.
	t.Run("non_wgs84_point_dropped", func(t *testing.T) {
		path := []seoulbus.PathPoint{
			straightPath[0],
			straightPath[1],
			{No: "3", Longitude: "203389.569", Latitude: "440840.9596"},
			{No: "4", Latitude: "37.502", Longitude: "127.0"},
			{No: "5", Latitude: "37.503", Longitude: "127.0"},
		}
		out, _ := buildZip(t, inputs{buses: []BusRoute{straightRoute("37.5025", path)}})
		want := `shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence,shape_dist_traveled
BSH_100100047_0,37.500000,127.000000,1,0.00
BSH_100100047_0,37.501000,127.000000,2,111.19
BSH_100100047_0,37.502000,127.000000,3,222.39
BSH_100100047_0,37.502500,127.000000,4,277.99
`
		if got := zipText(t, out, "shapes.txt"); got != want {
			t.Errorf("shapes = %q, want %q", got, want)
		}
	})
}
