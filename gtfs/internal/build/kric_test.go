package build

import (
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
)

// 레일포털 시각표가 있는 노선(경의중앙·우이신설)의 파일럿 route·trip 은 버리고 그 노선 파일럿 정차역에 붙인 시각표
// trip 을 넣는다. 다른 노선(신분당선) 파일럿은 그대로다. 역 매칭: 괄호 앞 이름(파일럿 "옥수(경의중앙선)" ↔ 레일포털
// "옥수", "파주(두원대학)" ↔ "파주"), 동명이면 최근접, 이름이 없으면 300m 안 최근접(이촌 → 파일럿 "이촌역"), 그것도
// 없으면 정차 제외.
func TestKRICRows(t *testing.T) {
	subway := newKRICRowsSubway()
	timetable := newKRICRowsTimetable()
	out, _ := buildZip(t, inputs{subway: subway, kric: timetable})
	t.Run("pilot_line_trips_replaced_by_timetable_trains", func(t *testing.T) {
		checkKRICRowsPilotLineTripsReplacedByTimetableTrains(t, out)
	})
	// 노선 코드별 색과 글자색이 붙는다. 시각표가 없어 파일럿으로 남는 노선도 코드로 색을 찾는다.
	t.Run("lines_become_routes_named_after_pilot", func(t *testing.T) {
		checkKRICRowsLinesBecomeRoutesNamedAfterPilot(t, out)
	})
	t.Run("stations_matched_by_name_then_nearest", func(t *testing.T) {
		checkKRICRowsStationsMatchedByNameThenNearest(t, out)
	})
	t.Run("line_without_saturday_adds_satsun_service_and_operator_agencies", func(t *testing.T) {
		checkKRICRowsLineWithoutSaturdayAddsSaturdaySundayService(t, out)
	})
}

func newKRICRowsSubway() *ktdb.Subway {
	return &ktdb.Subway{
		Routes: []ktdb.Row{{"route_id": "RR_ACC1_S-1-KJ-1D", "route_short_name": "경의중앙선", "route_long_name": "경의중앙선<하행>"},
			{"route_id": "RR_ACC1_S-1-KJ-1U", "route_short_name": "경의중앙선", "route_long_name": "경의중앙선<상행>"},
			{"route_id": "RR_ACC1_S-1-WS-1D", "route_long_name": "우이신설<하행>"}, // 이름이 없으면 시각표 노선 이름
			{"route_id": "RR_ACC1_S-1-SB-1D", "route_short_name": "신분당선", "route_long_name": "신분당선<하행>"}},
		Trips: []ktdb.Row{{"route_id": "RR_ACC1_S-1-KJ-1D", "trip_id": "PKJ"},
			{"route_id": "RR_ACC1_S-1-KJ-1U", "trip_id": "PKJU"}, {"route_id": "RR_ACC1_S-1-WS-1D", "trip_id": "PWS"},
			{"route_id": "RR_ACC1_S-1-SB-1D", "trip_id": "PSB"}},
		StopTimes: []ktdb.Row{
			pilotStopTime("PKJ", "17:00:00", "RS_1007", "1"), pilotStopTime("PKJ", "17:02:00", "RS_1009", "2"),
			pilotStopTime("PKJ", "17:08:00", "RS_1008", "3"),
			pilotStopTime("PKJU", "17:00:00", "RS_1300", "1"), pilotStopTime("PKJU", "17:30:00", "RS_1301", "2"),
			pilotStopTime("PWS", "06:00:00", "RS_4701", "1"), pilotStopTime("PWS", "06:02:00", "RS_4702", "2"),
			pilotStopTime("PSB", "06:00:00", "RS_4307", "1"), pilotStopTime("PSB", "06:03:00", "RS_4308", "2"),
		},
		Stops: []ktdb.Row{
			{"stop_id": "RS_1007", "stop_name": "용산(경의중앙선)", "stop_lat": "37.5299", "stop_lon": "126.9648"},
			{"stop_id": "RS_1008", "stop_name": "옥수(경의중앙선)", "stop_lat": "37.5405", "stop_lon": "127.0177"},
			{"stop_id": "RS_1009", "stop_name": "이촌역", "stop_lat": "37.5226", "stop_lon": "126.9739"}, // 이름 불일치, 12m
			{"stop_id": "RS_1300", "stop_name": "파주", "stop_lat": "37.8330", "stop_lon": "126.7970"},
			{"stop_id": "RS_1301", "stop_name": "파주", "stop_lat": "37.9", "stop_lon": "126.5"}, // 동명, 멀다
			{"stop_id": "RS_4701", "stop_name": "북한산우이", "stop_lat": "37.663", "stop_lon": "127.012"},
			{"stop_id": "RS_4702", "stop_name": "솔밭공원", "stop_lat": "37.658", "stop_lon": "127.013"},
			{"stop_id": "RS_4307", "stop_name": "강남(신분당선)", "stop_lat": "37.4966", "stop_lon": "127.0283"},
			{"stop_id": "RS_4308", "stop_name": "양재(신분당선)", "stop_lat": "37.4843", "stop_lon": "127.0344"},
		},
	}
}

func newKRICRowsTimetable() *kric.Timetable {
	return &kric.Timetable{
		Lines: map[string]*kric.Line{
			"KJ": {Operator: "KR", Name: "경의중앙", Stations: []kric.Station{
				{Code: "K110", Name: "용산", Order: 1, Latitude: 37.5299, Longitude: 126.9648},
				{Code: "K111", Name: "이촌", Order: 2, Latitude: 37.5225, Longitude: 126.9738},
				{Code: "K114", Name: "옥수", Order: 5, Latitude: 37.5405, Longitude: 127.0177},
				{Code: "K334", Name: "파주(두원대학)", Order: 50, Latitude: 37.8330, Longitude: 126.7970},
				{Code: "K999", Name: "없는역", Order: 60, Latitude: 37.9, Longitude: 126.9},
			}},
			"WS": {Operator: "UI", Name: "우이신설", HasSaturday: true, Stations: []kric.Station{
				{Code: "S110", Name: "북한산우이", Order: 1, Latitude: 37.663, Longitude: 127.012},
				{Code: "S111", Name: "솔밭공원", Order: 2, Latitude: 37.658, Longitude: 127.013},
			}},
		},
		Trains: []kric.Train{
			// 상행(순서 증가), 기점 도착 없음·종점 출발 없음, 없는역은 빠진다
			{Line: "KJ", Day: "8", No: "K5003", Terminal: "K334", Stops: []kric.StopTime{
				{Code: "K110", Departure: "05:01:00"}, {Code: "K111", Arrival: "05:04:00", Departure: "05:04:30"},
				{Code: "K999", Arrival: "05:06:00", Departure: "05:06:30"}, {Code: "K334", Arrival: "05:40:00"}}},
			// 하행 휴일 → 토요일 시각표가 없는 노선이라 SATSUN. 종점 코드가 역 목록에 없으면 마지막 정차 이름
			{Line: "KJ", Day: "9", No: "K5166", Terminal: "K000", Stops: []kric.StopTime{
				{Code: "K114", Arrival: "24:05:00", Departure: "24:05:30"}, {Code: "K110", Arrival: "24:11:00"}}},
			// 정차 2개 미만(없는역 + 1개) → 뺀다
			{Line: "KJ", Day: "8", No: "K1", Terminal: "K111", Stops: []kric.StopTime{
				{Code: "K999", Departure: "06:00:00"}, {Code: "K111", Arrival: "06:03:00"}}},
			// 시각 역행 → 뺀다
			{Line: "KJ", Day: "8", No: "K2", Terminal: "K114", Stops: []kric.StopTime{
				{Code: "K110", Departure: "07:00:00"}, {Code: "K111", Arrival: "06:59:00", Departure: "07:03:30"},
				{Code: "K114", Arrival: "07:10:00"}}},
			// 우이신설 토요일 → SAT
			{Line: "WS", Day: "7", No: "1508", Terminal: "S111", Stops: []kric.StopTime{
				{Code: "S110", Departure: "06:00:00"}, {Code: "S111", Arrival: "06:02:00"}}},
		},
	}
}

func checkKRICRowsPilotLineTripsReplacedByTimetableTrains(t *testing.T, out string) {
	want := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
RR_ACC1_S-1-SB-1D,ALL,PSB,,0,,
K_KJ,WEEKDAY,K_KJ_WEEKDAY_K5003,파주(두원대학),0,,
K_KJ,SATSUN,K_KJ_SATSUN_K5166,용산,1,,
K_WS,SAT,K_WS_SAT_1508,솔밭공원,0,,
`
	if got := zipText(t, out, "trips.txt"); got != want {
		t.Errorf("trips = %q, want %q", got, want)
	}
}

func checkKRICRowsLinesBecomeRoutesNamedAfterPilot(t *testing.T, out string) {
	want := `route_id,agency_id,route_short_name,route_long_name,route_type,route_color,route_text_color
RR_ACC1_S-1-SB-1D,A1,신분당선,신분당선<하행>,1,D4003B,FFFFFF
K_KJ,A_KR,경의중앙선,경의중앙선,1,77C4A3,000000
K_WS,A_UI,우이신설,우이신설,1,B0CE18,000000
`
	if got := zipText(t, out, "routes.txt"); got != want {
		t.Errorf("routes = %q, want %q", got, want)
	}
}

func checkKRICRowsStationsMatchedByNameThenNearest(t *testing.T, out string) {
	want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
PSB,06:00:00,06:00:00,RS_4307,1,,,
PSB,06:03:00,06:03:00,RS_4308,2,,,
K_KJ_WEEKDAY_K5003,05:01:00,05:01:00,RS_1007,1,,,
K_KJ_WEEKDAY_K5003,05:04:00,05:04:30,RS_1009,2,,,
K_KJ_WEEKDAY_K5003,05:40:00,05:40:00,RS_1300,3,,,
K_KJ_SATSUN_K5166,24:05:00,24:05:30,RS_1008,1,,,
K_KJ_SATSUN_K5166,24:11:00,24:11:00,RS_1007,2,,,
K_WS_SAT_1508,06:00:00,06:00:00,RS_4701,1,,,
K_WS_SAT_1508,06:02:00,06:02:00,RS_4702,2,,,
`
	if got := zipText(t, out, "stop_times.txt"); got != want {
		t.Errorf("stop_times = %q, want %q", got, want)
	}
}

func checkKRICRowsLineWithoutSaturdayAddsSaturdaySundayService(t *testing.T, out string) {
	calendar := `service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date
ALL,1,1,1,1,1,1,1,20260101,20301231
WEEKDAY,1,1,1,1,1,0,0,20260101,20301231
SAT,0,0,0,0,0,1,0,20260101,20301231
SUN,0,0,0,0,0,0,1,20260101,20301231
SATSUN,0,0,0,0,0,1,1,20260101,20301231
`
	agency := `agency_id,agency_name,agency_url,agency_timezone
A_SEOULBUS,서울시 버스,https://bus.go.kr,Asia/Seoul
A1,KTDB 도시철도 파일럿,http://www.ktdb.go.kr/,Asia/Seoul
A_KR,코레일,https://data.kric.go.kr/,Asia/Seoul
A_UI,우이신설경전철,https://data.kric.go.kr/,Asia/Seoul
`
	got := []string{zipText(t, out, "calendar.txt"), zipText(t, out, "agency.txt")}
	if want := []string{calendar, agency}; !reflect.DeepEqual(got, want) {
		t.Errorf("calendar, agency = %q, want %q", got, want)
	}
}
