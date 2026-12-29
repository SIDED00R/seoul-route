package build

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// 파일럿은 한 번 받은 파일이라 그 뒤 생긴 역과 바뀐 이름을 시각표에서 가져온다. 빠뜨리면 그 역의 정차가 조용히 사라진다.
func TestStationUpdates(t *testing.T) {
	out, report := buildZip(t, inputs{subway: newStationUpdatesSubway(), metro: newStationUpdatesMetro(),
		kric: newStationUpdatesKRIC()})
	stops := zipText(t, out, "stops.txt")
	t.Run("station_missing_from_pilot_added_with_parent_and_stop_time", func(t *testing.T) {
		checkStationUpdatesNewStationAdded(t, stops, zipText(t, out, "stop_times.txt"), report)
	})
	t.Run("renamed_station_keeps_line_suffix", func(t *testing.T) {
		checkStationUpdatesRenamedStation(t, stops)
	})
	// 7호선만 새 이름이다. 7호선 승강장만 고치면 부모역이 갈려 환승 통로가 사라진다.
	t.Run("transfer_station_renamed_on_one_line_keeps_name", func(t *testing.T) {
		row := "\nRS_ACC1_S-1-2738,환승(7호선),37.4869,126.9818,,ST_환승\n"
		if !strings.Contains(stops, row) {
			t.Errorf("stops 에 %q 가 없다: %q", row, stops)
		}
	})
	// 레일포털은 환승역 이름 끝에 "역" 을 붙이기도 한다. 떼지 않으면 다른 노선 승강장과 부모역이 갈린다.
	t.Run("new_transfer_station_joins_existing_parent", func(t *testing.T) {
		checkStationUpdatesNewTransferStation(t, stops)
	})
	t.Run("new_station_placed_on_existing_one_keeps_its_name", func(t *testing.T) {
		row := "\nRS_ACC1_S-1-3110,계양,37.5715,126.7360,,ST_계양\n"
		if !strings.Contains(stops, row) {
			t.Errorf("stops 에 %q 가 없다: %q", row, stops)
		}
	})
	t.Run("report_lists_changes_and_stations_without_place", func(t *testing.T) {
		got := [][]string{report.NewStations, report.RenamedStations, report.KeptStationNames, report.UnplacedStations}
		want := [][]string{{"갈아타는곳역(인천1호선)", "아라(인천1호선)"}, {"옛이름→새이름", "화전→항공대"}, {"환승→새환승"},
			{"겹친곳(인천1호선)", "먼역(인천1호선)", "모르는역(4호선)"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func checkStationUpdatesNewStationAdded(t *testing.T, stops, stopTimes string, report *Report) {
	t.Helper()
	for _, row := range []string{
		"\nRS_KRIC_I1_109,아라,37.592200,126.713300,,ST_아라\n", "\nST_아라,아라,37.592200,126.713300,1,\n",
	} {
		if !strings.Contains(stops, row) {
			t.Errorf("stops 에 %q 가 없다: %q", row, stops)
		}
	}
	row := "\nK_I1_WEEKDAY_1001,05:00:00,05:00:00,RS_KRIC_I1_109,1,,,\n"
	if !strings.Contains(stopTimes, row) {
		t.Errorf("stop_times 에 %q 가 없다: %q", row, stopTimes)
	}
	if report.KRICSkippedStopCount != 2 {
		t.Errorf("KRICSkippedStopCount = %d, want 2(겹친곳, 먼역)", report.KRICSkippedStopCount)
	}
}

func checkStationUpdatesRenamedStation(t *testing.T, stops string) {
	t.Helper()
	for _, row := range []string{
		"\nRS_ACC1_S-1-0409,새이름(4호선),37.6701,127.0789,,ST_새이름\n",
		"\nRS_ACC1_S-1-1300,항공대,37.6028,126.8684,,ST_항공대\n",
		"\nRS_ACC1_S-1-1301,4·19길,37.6128,126.8784,,ST_4·19길\n", // 표기만 다르다
	} {
		if !strings.Contains(stops, row) {
			t.Errorf("stops 에 %q 가 없다: %q", row, stops)
		}
	}
}

func checkStationUpdatesNewTransferStation(t *testing.T, stops string) {
	t.Helper()
	for _, row := range []string{
		"\nRS_ACC1_S-1-0450,갈아타는곳(4호선),37.5600,126.7500,,ST_갈아타는곳\n",
		"\nRS_KRIC_I1_108,갈아타는곳,37.560100,126.750100,,ST_갈아타는곳\n",
	} {
		if !strings.Contains(stops, row) {
			t.Errorf("stops 에 %q 가 없다: %q", row, stops)
		}
	}
}

func newStationUpdatesSubway() *ktdb.Subway {
	return &ktdb.Subway{
		Routes: []ktdb.Row{{"route_id": "RR_ACC1_S-1-04-1D", "route_short_name": "4호선"},
			{"route_id": "RR_ACC1_S-1-07-1D", "route_short_name": "7호선"},
			{"route_id": "RR_ACC1_S-1-I1-1D", "route_short_name": "인천1호선"},
			{"route_id": "RR_ACC1_S-1-KJ-1D", "route_short_name": "경의중앙선"}},
		Trips: []ktdb.Row{{"route_id": "RR_ACC1_S-1-I1-1D", "trip_id": "PI1"},
			{"route_id": "RR_ACC1_S-1-KJ-1D", "trip_id": "PKJ"}},
		StopTimes: []ktdb.Row{
			pilotStopTime("PI1", "05:00:00", "RS_ACC1_S-1-3110", "1"), pilotStopTime("PI1", "05:03:00", "RS_ACC1_S-1-3111", "2"),
			pilotStopTime("PKJ", "05:00:00", "RS_ACC1_S-1-1300", "1"), pilotStopTime("PKJ", "05:03:00", "RS_ACC1_S-1-1301", "2"),
		},
		Stops: []ktdb.Row{
			{"stop_id": "RS_ACC1_S-1-0409", "stop_name": "옛이름(4호선)", "stop_lat": "37.6701", "stop_lon": "127.0789"},
			{"stop_id": "RS_ACC1_S-1-0432", "stop_name": "환승(4호선)", "stop_lat": "37.4865", "stop_lon": "126.9817"},
			{"stop_id": "RS_ACC1_S-1-0450", "stop_name": "갈아타는곳(4호선)", "stop_lat": "37.5600", "stop_lon": "126.7500"},
			{"stop_id": "RS_ACC1_S-1-2738", "stop_name": "환승(7호선)", "stop_lat": "37.4869", "stop_lon": "126.9818"},
			{"stop_id": "RS_ACC1_S-1-3110", "stop_name": "계양", "stop_lat": "37.5715", "stop_lon": "126.7360"},
			{"stop_id": "RS_ACC1_S-1-3111", "stop_name": "귤현", "stop_lat": "37.5665", "stop_lon": "126.7424"},
			{"stop_id": "RS_ACC1_S-1-1300", "stop_name": "화전", "stop_lat": "37.6028", "stop_lon": "126.8684"},
			{"stop_id": "RS_ACC1_S-1-1301", "stop_name": "4·19길", "stop_lat": "37.6128", "stop_lon": "126.8784"},
		},
	}
}

func newStationUpdatesMetro() *seoulmetro.Timetable {
	return &seoulmetro.Timetable{Trains: []seoulmetro.Train{
		{Line: "4", Day: "DAY", Code: "4001", Direction: "UP", Stops: []seoulmetro.StopTime{
			{Code: "0409", Name: "새이름역", Departure: "05:00:00"}, {Code: "0432", Name: "환승", Arrival: "05:40:00"},
			{Code: "9999", Name: "모르는역", Arrival: "05:50:00"}}},
		{Line: "7", Day: "DAY", Code: "7001", Direction: "UP", Stops: []seoulmetro.StopTime{
			{Code: "2738", Name: "새환승", Departure: "05:00:00"}, {Code: "2738", Name: "새환승", Arrival: "05:40:00"}}},
	}}
}

func newStationUpdatesKRIC() *kric.Timetable {
	return &kric.Timetable{
		Lines: map[string]*kric.Line{
			"I1": {Operator: "IC", Name: "인천1호선", Stations: []kric.Station{
				{Code: "108", Name: "갈아타는곳역", Order: 0, Latitude: 37.5601, Longitude: 126.7501},
				{Code: "109", Name: "아라", Order: 1, Latitude: 37.5922, Longitude: 126.7133},
				{Code: "110", Name: "계양", Order: 2, Latitude: 37.5715, Longitude: 126.7360},
				{Code: "997", Name: "겹친곳", Order: 3, Latitude: 37.5716, Longitude: 126.7361}, // 계양 좌표가 잘못 적혔다
				{Code: "999", Name: "먼역", Order: 3, Latitude: 35.9, Longitude: 128.6},        // 다른 도시 좌표
				{Code: "998", Name: "안서는역", Order: 4, Latitude: 37.5723, Longitude: 126.7460},
			}},
			"KJ": {Operator: "KR", Name: "경의중앙", Stations: []kric.Station{
				{Code: "K318", Name: "항공대", Order: 1, Latitude: 37.6029, Longitude: 126.8685},
				{Code: "K319", Name: "4.19길역", Order: 2, Latitude: 37.6129, Longitude: 126.8785},
			}},
		},
		Trains: []kric.Train{
			{Line: "I1", Day: "8", Number: "1001", Terminal: "999", Stops: []kric.StopTime{
				{Code: "109", Departure: "05:00:00"}, {Code: "110", Arrival: "05:04:00", Departure: "05:04:30"},
				{Code: "997", Arrival: "05:06:00", Departure: "05:06:30"},
				{Code: "108", Arrival: "05:08:00", Departure: "05:08:30"}, {Code: "999", Arrival: "05:10:00"}}},
			{Line: "KJ", Day: "8", Number: "K1", Terminal: "K319", Stops: []kric.StopTime{
				{Code: "K318", Departure: "05:00:00"}, {Code: "K319", Arrival: "05:04:00"}}},
		},
	}
}
