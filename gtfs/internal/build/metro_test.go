package build

import (
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// 시각표 열차 → route(호선/급행)·trip(요일 service, 방향, 도착역)·stop_times(기점 도착=출발, 종점 출발=도착).
// 파일럿에 없는 역은 정차만 빼고, 정차가 2개 미만이거나 시각이 역행하면 열차를 뺀다. 파일럿 1~9호선 trip 은 버리고
// 나머지 노선(신분당선) trip 은 그대로 둔다.
func TestMetroRows(t *testing.T) {
	subway := newMetroRowsSubway()
	timetable := newMetroRowsTimetable()
	out, _ := buildZip(t, inputs{subway: subway, metro: timetable})
	t.Run("pilot_metro_trips_replaced_by_timetable_trains", func(t *testing.T) {
		checkMetroRowsPilotTripsReplacedByTimetableTrains(t, out)
	})
	// 호선 색이 붙고 급행도 같은 색이다. 9호선은 배경이 밝아 글자색이 검정이다.
	t.Run("lines_become_routes_with_express_suffix", func(t *testing.T) {
		checkMetroRowsLinesBecomeRoutesWithExpressSuffix(t, out)
	})
	t.Run("terminal_times_filled_and_unknown_stops_dropped", func(t *testing.T) {
		checkMetroRowsTerminalTimesFilledAndUnknownStopsDropped(t, out)
	})
	t.Run("day_services_and_agency_added", func(t *testing.T) {
		checkMetroRowsDayServicesAndAgencyAdded(t, out)
	})
}

func newMetroRowsSubway() *ktdb.Subway {
	return &ktdb.Subway{
		Routes: []ktdb.Row{{"route_id": "RR_ACC1_S-1-07-1D", "route_short_name": "7호선", "route_long_name": "7호선<하행>"},
			{"route_id": "RR_ACC1_S-1-SB-1D", "route_short_name": "신분당선", "route_long_name": "신분당선<하행>"}},
		Trips: []ktdb.Row{{"route_id": "RR_ACC1_S-1-07-1D", "trip_id": "P7"},
			{"route_id": "RR_ACC1_S-1-SB-1D", "trip_id": "PSB"}},
		StopTimes: []ktdb.Row{
			pilotStopTime("P7", "17:04:00", "RS_ACC1_S-1-2731", "1"), pilotStopTime("P7", "17:06:00", "RS_ACC1_S-1-2732", "2"),
			pilotStopTime("PSB", "06:00:00", "RS_ACC1_S-1-4307", "1"), pilotStopTime("PSB", "06:03:00", "RS_ACC1_S-1-4308", "2"),
		},
		Stops: []ktdb.Row{
			{"stop_id": "RS_ACC1_S-1-2731", "stop_name": "청담(7호선)", "stop_lat": "37.5193", "stop_lon": "127.0532"},
			{"stop_id": "RS_ACC1_S-1-2732", "stop_name": "강남구청(7호선)", "stop_lat": "37.5172", "stop_lon": "127.0412"},
			{"stop_id": "RS_ACC1_S-1-2733", "stop_name": "학동(7호선)", "stop_lat": "37.5142", "stop_lon": "127.0316"},
			{"stop_id": "RS_ACC1_S-1-4101", "stop_name": "개화(9호선)", "stop_lat": "37.5786", "stop_lon": "126.7980"},
			{"stop_id": "RS_ACC1_S-1-4103", "stop_name": "김포공항(9호선)", "stop_lat": "37.5617", "stop_lon": "126.8013"},
			{"stop_id": "RS_ACC1_S-1-0222", "stop_name": "강남(2호선)", "stop_lat": "37.4979", "stop_lon": "127.0276"},
			{"stop_id": "RS_ACC1_S-1-0260", "stop_name": "까치산(2호선)", "stop_lat": "37.5317", "stop_lon": "126.8467"},
			{"stop_id": "RS_ACC1_S-1-4307", "stop_name": "강남(신분당선)", "stop_lat": "37.4966", "stop_lon": "127.0283"},
			{"stop_id": "RS_ACC1_S-1-4308", "stop_name": "양재(신분당선)", "stop_lat": "37.4843", "stop_lon": "127.0344"},
		},
	}
}

func newMetroRowsTimetable() *seoulmetro.Timetable {
	return &seoulmetro.Timetable{Trains: []seoulmetro.Train{
		{Line: "7", Day: "DAY", Code: "7006", Direction: "DOWN", Destination: "온수", Stops: []seoulmetro.StopTime{
			{Code: "2731", Departure: "05:39:00"}, {Code: "2732", Arrival: "05:41:30", Departure: "05:41:50"},
			{Code: "2733", Arrival: "05:43:20"}}},
		// 9999 는 파일럿에 없는 역.
		{Line: "9", Day: "END", Code: "9502", Direction: "UP", Express: true, Destination: "중앙보훈병원",
			Stops: []seoulmetro.StopTime{
				{Code: "4101", Departure: "23:58:00"}, {Code: "9999", Arrival: "24:01:00", Departure: "24:01:30"},
				{Code: "4103", Arrival: "24:03:00"}}},
		{Line: "2", Day: "SAT", Code: "2001", Direction: "IN", Stops: []seoulmetro.StopTime{
			{Code: "0222", Departure: "06:00:00"}, {Code: "9998", Arrival: "06:02:00"}}},
		// 까치산: 코드 0200 은 파일럿에 없지만 이름 "까치산(2호선)" 으로 찾는다.
		{Line: "2", Day: "DAY", Code: "2300", Direction: "OUT", Destination: "까치산", Stops: []seoulmetro.StopTime{
			{Code: "0222", Arrival: "07:00:00", Departure: "07:00:30"},
			{Code: "0200", Name: "까치산", Arrival: "07:05:00", Departure: "07:05:00"}}},
		// 둘째 정차 도착 < 첫 정차 출발.
		{Line: "9", Day: "SAT", Code: "C9199", Direction: "DOWN", Destination: "동작", Stops: []seoulmetro.StopTime{
			{Code: "4101", Departure: "23:18:00"}, {Code: "4103", Arrival: "23:10:00", Departure: "23:58:05"},
			{Code: "4101", Arrival: "23:59:00"}}},
		// 출발 < 도착인 정차(신논현 24:02:10 → 24:00:00).
		{Line: "9", Day: "SAT", Code: "C9201", Direction: "DOWN", Destination: "신논현", Stops: []seoulmetro.StopTime{
			{Code: "4101", Departure: "23:31:00"}, {Code: "4103", Arrival: "24:02:10", Departure: "24:00:00"},
			{Code: "4101", Arrival: "24:05:00"}}},
	}}
}

func checkMetroRowsPilotTripsReplacedByTimetableTrains(t *testing.T, out string) {
	want := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
RR_ACC1_S-1-SB-1D,ALL,PSB,,0,,
M_7,WEEKDAY,M_7_DAY_7006,온수,1,,
M_9_X,SUN,M_9_END_9502,중앙보훈병원,0,,
M_2,WEEKDAY,M_2_DAY_2300,까치산,1,,
`
	if got := zipText(t, out, "trips.txt"); got != want {
		t.Errorf("trips = %q, want %q", got, want)
	}
}

func checkMetroRowsLinesBecomeRoutesWithExpressSuffix(t *testing.T, out string) {
	want := `route_id,agency_id,route_short_name,route_long_name,route_type,route_color,route_text_color
RR_ACC1_S-1-SB-1D,A1,신분당선,신분당선<하행>,1,D4003B,FFFFFF
M_7,A_SEOULMETRO,7호선,7호선,1,747F00,FFFFFF
M_9_X,A_SEOULMETRO,9호선,9호선(급행),1,BDB092,000000
M_2,A_SEOULMETRO,2호선,2호선,1,00A84D,FFFFFF
`
	if got := zipText(t, out, "routes.txt"); got != want {
		t.Errorf("routes = %q, want %q", got, want)
	}
}

func checkMetroRowsTerminalTimesFilledAndUnknownStopsDropped(t *testing.T, out string) {
	want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
PSB,06:00:00,06:00:00,RS_ACC1_S-1-4307,1,,,
PSB,06:03:00,06:03:00,RS_ACC1_S-1-4308,2,,,
M_7_DAY_7006,05:39:00,05:39:00,RS_ACC1_S-1-2731,1,,,
M_7_DAY_7006,05:41:30,05:41:50,RS_ACC1_S-1-2732,2,,,
M_7_DAY_7006,05:43:20,05:43:20,RS_ACC1_S-1-2733,3,,,
M_9_END_9502,23:58:00,23:58:00,RS_ACC1_S-1-4101,1,,,
M_9_END_9502,24:03:00,24:03:00,RS_ACC1_S-1-4103,2,,,
M_2_DAY_2300,07:00:00,07:00:30,RS_ACC1_S-1-0222,1,,,
M_2_DAY_2300,07:05:00,07:05:00,RS_ACC1_S-1-0260,2,,,
`
	if got := zipText(t, out, "stop_times.txt"); got != want {
		t.Errorf("stop_times = %q, want %q", got, want)
	}
}

func checkMetroRowsDayServicesAndAgencyAdded(t *testing.T, out string) {
	calendar := `service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date
ALL,1,1,1,1,1,1,1,20260101,20301231
WEEKDAY,1,1,1,1,1,0,0,20260101,20301231
SAT,0,0,0,0,0,1,0,20260101,20301231
SUN,0,0,0,0,0,0,1,20260101,20301231
`
	agency := `agency_id,agency_name,agency_url,agency_timezone
A_SEOULBUS,서울시 버스,https://bus.go.kr,Asia/Seoul
A1,KTDB 도시철도 파일럿,http://www.ktdb.go.kr/,Asia/Seoul
A_SEOULMETRO,서울교통공사,http://www.seoulmetro.co.kr/,Asia/Seoul
`
	got := []string{zipText(t, out, "calendar.txt"), zipText(t, out, "agency.txt")}
	if want := []string{calendar, agency}; !reflect.DeepEqual(got, want) {
		t.Errorf("calendar, agency = %q, want %q", got, want)
	}
}
