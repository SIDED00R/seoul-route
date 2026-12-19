package build

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// 2호선 선로는 동쪽으로 불룩하게 휘어 있다(A 37.500 → 37.510,127.003 → C 37.520). 역 B 는 휜 꼭짓점에 있다.
var railWays = []osm.RailWay{{Reference: "2", ID: 1, Nodes: []osm.RailNode{
	{ID: 1, Latitude: 37.500, Longitude: 127.000}, {ID: 2, Latitude: 37.510, Longitude: 127.003},
	{ID: 3, Latitude: 37.520, Longitude: 127.000}}}}

// railSubway 는 역 A·B·C 와 선로가 없는 곳(추출 범위 밖)의 FAR, 모르는 노선 파일럿 trip 하나다. firstLongitude 는 A 의 경도.
func railSubway(firstLongitude string) *ktdb.Subway {
	return &ktdb.Subway{
		Routes: []ktdb.Row{{"route_id": "RR_ACC1_S-1-ZZ-1D", "route_short_name": "모르는 노선", "route_long_name": "-"}},
		Trips:  []ktdb.Row{{"route_id": "RR_ACC1_S-1-ZZ-1D", "trip_id": "unknown"}},
		StopTimes: []ktdb.Row{pilotStopTime("unknown", "09:00:00", "RS_ACC1_S-1-0201", "1"),
			pilotStopTime("unknown", "09:02:00", "RS_ACC1_S-1-0202", "2")},
		Stops: []ktdb.Row{
			{"stop_id": "RS_ACC1_S-1-0201", "stop_name": "가(2호선)", "stop_lat": "37.5002", "stop_lon": firstLongitude},
			{"stop_id": "RS_ACC1_S-1-0202", "stop_name": "나(2호선)", "stop_lat": "37.510", "stop_lon": "127.0031"},
			{"stop_id": "RS_ACC1_S-1-0203", "stop_name": "다(2호선)", "stop_lat": "37.5198", "stop_lon": "127.0001"},
			{"stop_id": "RS_ACC1_S-1-0299", "stop_name": "라(2호선)", "stop_lat": "37.600", "stop_lon": "127.000"},
		},
	}
}

func railTrain(line, code string, express bool, stops ...seoulmetro.StopTime) seoulmetro.Train {
	return seoulmetro.Train{
		Line: line, Day: "DAY", Code: code, Direction: "IN", Express: express, Destination: "다", Stops: stops,
	}
}

func TestRailShapes(t *testing.T) {
	const stationA, stationB, stationC, far = "0201", "0202", "0203", "0299"
	metro := &seoulmetro.Timetable{Trains: []seoulmetro.Train{
		railTrain("2", "L1", false, at(stationA, "09:00:00"), at(stationB, "09:02:00"), at(stationC, "09:04:00")),
		railTrain("2", "L2", false, at(stationA, "09:10:00"), at(stationB, "09:12:00"), at(stationC, "09:14:00")),
		railTrain("2", "X1", true, at(stationA, "09:20:00"), at(stationC, "09:23:00")),
		railTrain("2", "BY", false, at(stationB, "09:30:00"), at(stationC, "09:32:00"), at(far, "09:40:00")),
		railTrain("3", "N3", false, at(stationA, "09:50:00"), at(stationB, "09:52:00")), // 3호선 선로가 없다
	}}
	t.Run("trips_follow_track_and_share_shape_per_stop_sequence", func(t *testing.T) {
		checkRailShapesTripsFollowTrackAndShareShape(t, metro)
	})
	// 역 좌표가 선로에서 100m 넘게 떨어져 있으면(A 가 서쪽으로 약 200m) shape 가 역 좌표를 거친다.
	t.Run("station_far_from_track_visited_by_shape", func(t *testing.T) {
		checkRailShapesStationFarFromTrackVisited(t, stationA, stationB)
	})
}

func checkRailShapesTripsFollowTrackAndShareShape(t *testing.T, metro *seoulmetro.Timetable) {
	out, _ := buildZip(t, inputs{subway: railSubway("127.0001"), metro: metro, rail: railWays})
	checkRailShapesTripsAndStopTimes(t, out)
	checkRailShapesVisitCurvedTrackVertex(t, out)
}

func checkRailShapesTripsAndStopTimes(t *testing.T, out string) {
	// 정차 순서가 같은 완행 둘은 shape 하나를 같이 쓴다. 3호선과 모르는 노선은 shape 가 없다.
	trips := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
RR_ACC1_S-1-ZZ-1D,ALL,unknown,,0,,
M_2,WEEKDAY,M_2_DAY_L1,다,0,R_1,
M_2,WEEKDAY,M_2_DAY_L2,다,0,R_1,
M_2_X,WEEKDAY,M_2_DAY_X1,다,0,R_2,
M_2,WEEKDAY,M_2_DAY_BY,다,0,R_3,
M_3,WEEKDAY,M_3_DAY_N3,다,0,,
`
	// 휜 선로 2,207m(직선 2,179m). B 는 그 가운데, C 는 shape 끝.
	stopTimes := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
unknown,09:00:00,09:00:00,RS_ACC1_S-1-0201,1,,,
unknown,09:02:00,09:02:00,RS_ACC1_S-1-0202,2,,,
M_2_DAY_L1,09:00:00,09:00:00,RS_ACC1_S-1-0201,1,0.00,,
M_2_DAY_L1,09:02:00,09:02:00,RS_ACC1_S-1-0202,2,1103.59,,
M_2_DAY_L1,09:04:00,09:04:00,RS_ACC1_S-1-0203,3,2207.18,,
M_2_DAY_L2,09:10:00,09:10:00,RS_ACC1_S-1-0201,1,0.00,,
M_2_DAY_L2,09:12:00,09:12:00,RS_ACC1_S-1-0202,2,1103.59,,
M_2_DAY_L2,09:14:00,09:14:00,RS_ACC1_S-1-0203,3,2207.18,,
M_2_DAY_X1,09:20:00,09:20:00,RS_ACC1_S-1-0201,1,0.00,,
M_2_DAY_X1,09:23:00,09:23:00,RS_ACC1_S-1-0203,2,2207.18,,
M_2_DAY_BY,09:30:00,09:30:00,RS_ACC1_S-1-0202,1,0.00,,
M_2_DAY_BY,09:32:00,09:32:00,RS_ACC1_S-1-0203,2,1103.58,,
M_2_DAY_BY,09:40:00,09:40:00,RS_ACC1_S-1-0299,3,10037.53,,
M_3_DAY_N3,09:50:00,09:50:00,RS_ACC1_S-1-0201,1,,,
M_3_DAY_N3,09:52:00,09:52:00,RS_ACC1_S-1-0202,2,,,
`
	got := []string{zipText(t, out, "trips.txt"), zipText(t, out, "stop_times.txt")}
	if want := []string{trips, stopTimes}; !reflect.DeepEqual(got, want) {
		t.Errorf("trips, stop_times = %q, want %q", got, want)
	}
}

func checkRailShapesVisitCurvedTrackVertex(t *testing.T, out string) {
	// 완행도 급행(B 통과)도 선로의 휜 꼭짓점을 지나고, 선로를 못 찾은 마지막 구간(C → FAR)은 역 좌표를 직선으로 잇는다.
	shapes := zipText(t, out, "shapes.txt")
	if !strings.Contains(shapes, "R_1,37.510000,127.003000,") {
		t.Errorf("shapes = %q, want local shape R_1 through 37.510000,127.003000", shapes)
	}
	if !strings.Contains(shapes, "R_2,37.510000,127.003000,") {
		t.Errorf("shapes = %q, want express shape R_2 through 37.510000,127.003000", shapes)
	}
	if !strings.Contains(shapes, "R_3,37.600000,127.000000,") {
		t.Errorf("shapes = %q, want shape R_3 ending at FAR 37.600000,127.000000", shapes)
	}
}

func checkRailShapesStationFarFromTrackVisited(t *testing.T, stationA, stationB string) {
	metro := &seoulmetro.Timetable{Trains: []seoulmetro.Train{
		railTrain("2", "L1", false, at(stationA, "09:00:00"), at(stationB, "09:02:00"))}}
	out, _ := buildZip(t, inputs{subway: railSubway("126.9978"), metro: metro, rail: railWays})
	// 역 좌표에서 시작해 약 200m 떨어진 선로의 붙은 자리로 들어간다.
	want := `shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence,shape_dist_traveled
R_1,37.500200,126.997800,1,0.00
R_1,37.500345,127.000103,2,203.84
`
	if got := zipText(t, out, "shapes.txt"); !strings.HasPrefix(got, want) {
		t.Errorf("shapes = %q, want prefix %q", got, want)
	}
}
