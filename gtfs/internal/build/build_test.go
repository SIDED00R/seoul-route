package build

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// inputs 는 Build 의 입력이다. 비운 필드는 nil 로 넘긴다.
type inputs struct {
	buses     []BusRoute
	subway    *ktdb.Subway
	entrances []osm.Entrance
	metro     *seoulmetro.Timetable
	kric      *kric.Timetable
	rail      []osm.RailWay
	stations  []osm.Station
}

// buildZip 은 임시 폴더에 Build 하고 zip 경로와 보고서를 돌려준다.
func buildZip(t *testing.T, in inputs) (string, *Report) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "g.zip")
	rep, err := Build(out, in.buses, in.subway, in.entrances, in.metro, in.kric, in.rail, in.stations)
	if err != nil {
		t.Fatal(err)
	}
	return out, rep
}

// zipText 는 zip 안 GTFS 파일 하나의 내용이다.
func zipText(t *testing.T, out, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	f, err := zr.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// zipNames 는 zip 안 파일 이름들이다(쓴 순서).
func zipNames(t *testing.T, out string) []string {
	t.Helper()
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := make([]string, len(zr.File))
	for i, f := range zr.File {
		names[i] = f.Name
	}
	return names
}

// busOnlyFiles 는 버스만 넣고 shape 이 없을 때 zip 안 파일들이다.
var busOnlyFiles = []string{"agency.txt", "calendar.txt", "routes.txt", "trips.txt", "stop_times.txt",
	"frequencies.txt", "stops.txt"}

// 간선(정차 38초) 3정류장. A→B 360m@36km/h, B→C 500m(속도 결측 → 18km/h).
func sampleRoute() BusRoute {
	return BusRoute{
		Route: seoulbus.Route{ID: "100100047", Name: "271", Type: "3", StartName: "용마문화복지센터", EndName: "월드컵파크7단지",
			FirstBus: "20260912041000", LastBus: "20260912003000", TermMinutes: "6"},
		Stops: []seoulbus.Stop{
			{Seq: "1", StationID: "106000101", Name: "A", Lon: "127.095", Lat: "37.586", SectDist: "0", SectSpd: "0"},
			{Seq: "2", StationID: "106000100", Name: "B", Lon: "127.096", Lat: "37.589", SectDist: "360", SectSpd: "36"},
			{Seq: "3", StationID: "106000097", Name: "C", Lon: "127.098", Lat: "37.592", SectDist: "500", SectSpd: "0"},
		},
	}
}

// sampleStopTimes 는 sampleRoute 그대로일 때 stop_times.txt 다. 누적 0, 74, 212초.
const sampleStopTimes = emptyStopTimes + `B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:01:14,00:01:14,BS_106000100,2,,,
B_100100047_T,00:03:32,00:03:32,BS_106000097,3,,,
`

// sampleFrequencies 는 sampleRoute 그대로일 때 frequencies.txt 다. 막차 00:30 은 자정 넘김이라 24:30:00 이다.
const sampleFrequencies = `trip_id,start_time,end_time,headway_secs,exact_times
B_100100047_T,04:10:00,24:30:00,360,1
`

// 행이 없는 GTFS 파일들(헤더만).
const emptyRoutes = `route_id,agency_id,route_short_name,route_long_name,route_type,route_color,route_text_color
`

const emptyTrips = `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
`

const emptyStopTimes = `trip_id,arrival_time,departure_time,stop_id,stop_sequence,` +
	`shape_dist_traveled,pickup_type,drop_off_type
`

const emptyFrequencies = `trip_id,start_time,end_time,headway_secs,exact_times
`

const emptyStops = `stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station
`

func TestBusRoute(t *testing.T) {
	// 방향마다 배차 trip 하나뿐이다. 막차는 frequencies 의 end_time 으로만 표현하고 절대시각 막차 trip(_LAST)은 만들지
	// 않는다(OTP 2.10 은 frequencies 가 있는 패턴의 시각표 trip 을 경로 탐색에 쓰지 않는다).
	t.Run("route_without_turnaround_writes_one_frequency_trip", func(t *testing.T) {
		out, rep := buildZip(t, inputs{buses: []BusRoute{sampleRoute()}})
		if rep.NBusRoutes != 1 || rep.NBusStops != 3 || rep.Routes[0].TravelSeconds != 212 {
			t.Errorf("NBusRoutes, NBusStops, TravelSeconds =%d, %d, %d, want 1, 3, 212", rep.NBusRoutes, rep.NBusStops,
				rep.Routes[0].TravelSeconds)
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
	})
	// 회차 지점(transYn=Y)에서 상행·하행 trip 으로 나뉜다. 하행 frequencies 는 회차지 도착 시각만큼 늦게 시작하고,
	// 하행 stop_times 는 회차지 0초 기준.
	t.Run("turnaround_stop_splits_directions_and_delays_return_frequency", func(t *testing.T) {
		b := sampleRoute()
		b.Stops = append(b.Stops, seoulbus.Stop{Seq: "4", StationID: "106000090", Name: "D", Lon: "127.099", Lat: "37.594",
			SectDist: "360", SectSpd: "36"}) // C→D 36+38 = 74 → 누적 286
		b.Stops[2].TransYn = "Y" // C 가 회차
		out, rep := buildZip(t, inputs{buses: []BusRoute{b}})
		if rep.Routes[0].TravelSeconds != 286 || rep.Routes[0].DroppedDirections != 0 {
			t.Errorf("TravelSeconds, DroppedDirections =%d, %d, want 286, 0", rep.Routes[0].TravelSeconds,
				rep.Routes[0].DroppedDirections)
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
	})
	// 서울 bbox 밖 정류장은 기록하지 않되 그 구간 주행시간은 누적된다.
	t.Run("middle_stop_outside_bbox_dropped_keeping_cumulative_time", func(t *testing.T) {
		b := sampleRoute()
		b.Stops[1].Lon = "127.300" // B 가 경기(bbox 밖)
		out, rep := buildZip(t, inputs{buses: []BusRoute{b}})
		if rep.NBusStops != 2 || rep.Routes[0].TravelSeconds != 212 {
			t.Errorf("NBusStops, TravelSeconds =%d, %d, want 2, 212", rep.NBusStops, rep.Routes[0].TravelSeconds)
		}
		want := `trip_id,arrival_time,departure_time,stop_id,stop_sequence,shape_dist_traveled,pickup_type,drop_off_type
B_100100047_T,00:00:00,00:00:00,BS_106000101,1,,,
B_100100047_T,00:03:32,00:03:32,BS_106000097,3,,,
`
		if got := zipText(t, out, "stop_times.txt"); got != want {
			t.Errorf("stop_times = %q, want %q", got, want)
		}
	})
	// 방향의 첫 정류장이 밖이면 배차 기준은 첫 안쪽 정류장: OTP 가 배차 trip 의 첫 stop_time 을 0 으로 정규화하므로
	// frequencies 시작을 그만큼(첫차+74초) 늦추고 상대시각은 0 부터 시작해야 한다.
	t.Run("first_stop_outside_bbox_delays_frequency_window", func(t *testing.T) {
		b := sampleRoute()
		b.Stops[0].Lon = "127.300" // A 가 밖, B·C 안
		out, _ := buildZip(t, inputs{buses: []BusRoute{b}})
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
	})
	// 안쪽 정류장이 2개 미만인 방향은 빼고, 전 방향이 빠지면 trip 없는 route 행도 남기지 않는다.
	t.Run("one_stop_inside_bbox_drops_route", func(t *testing.T) {
		b := sampleRoute()
		b.Stops[1].Lon, b.Stops[2].Lon = "127.300", "127.300"
		out, rep := buildZip(t, inputs{buses: []BusRoute{b}})
		if rep.Routes[0].DroppedDirections != 1 || rep.Routes[0].Skipped == "" || rep.NBusRoutes != 0 {
			t.Errorf("DroppedDirections, Skipped, NBusRoutes = %d, %q, %d, want 1, skipped, 0",
				rep.Routes[0].DroppedDirections, rep.Routes[0].Skipped, rep.NBusRoutes)
		}
		if got := zipText(t, out, "routes.txt"); got != emptyRoutes {
			t.Errorf("routes = %q, want header only", got)
		}
	})
	t.Run("blank_headway_skips_route", func(t *testing.T) {
		r := sampleRoute()
		r.Route.TermMinutes = " "
		out, rep := buildZip(t, inputs{buses: []BusRoute{r}})
		if rep.NBusRoutes != 0 || rep.Routes[0].Skipped == "" {
			t.Errorf("NBusRoutes, Skipped = %d, %q, want 0, skipped", rep.NBusRoutes, rep.Routes[0].Skipped)
		}
		if got := zipText(t, out, "frequencies.txt"); got != emptyFrequencies {
			t.Errorf("frequencies = %q, want header only", got)
		}
	})
}

// 정차시간은 노선유형별: 간선 38(TestBusRoute), 지선·미측정 유형 30, 마을·광역·공항 0.
func TestDwellSeconds(t *testing.T) {
	t.Run("branch_route_dwells_30s_per_stop", func(t *testing.T) {
		b := sampleRoute()
		b.Route.Type = "4"
		out, _ := buildZip(t, inputs{buses: []BusRoute{b}})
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
		b := sampleRoute()
		b.Route.Type = "2"
		out, _ := buildZip(t, inputs{buses: []BusRoute{b}})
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

// pilotLines 는 파일럿 3호선·경의중앙선 노선 하나씩이다.
func pilotLines() *ktdb.Subway {
	return &ktdb.Subway{
		Routes: []ktdb.Row{
			{"route_id": "RR_ACC1_S-1-03-1D", "route_short_name": "3호선", "route_long_name": "3호선<하행>"},
			{"route_id": "RR_ACC1_S-1-KJ-1D", "route_short_name": "경의중앙선", "route_long_name": "경의중앙선<하행>"}},
		Trips: []ktdb.Row{{"route_id": "RR_ACC1_S-1-03-1D", "trip_id": "P3"},
			{"route_id": "RR_ACC1_S-1-KJ-1D", "trip_id": "PKJ"}},
		StopTimes: []ktdb.Row{
			pilotST("P3", "17:04:00", "RS_ACC1_S-1-0301", "1"), pilotST("P3", "17:06:00", "RS_ACC1_S-1-0302", "2"),
			pilotST("PKJ", "17:04:00", "RS_1007", "1"), pilotST("PKJ", "17:06:00", "RS_1009", "2"),
		},
		Stops: []ktdb.Row{
			{"stop_id": "RS_ACC1_S-1-0301", "stop_name": "A(3호선)", "stop_lat": "37.5193", "stop_lon": "127.0532"},
			{"stop_id": "RS_ACC1_S-1-0302", "stop_name": "B(3호선)", "stop_lat": "37.5172", "stop_lon": "127.0412"},
			{"stop_id": "RS_ACC1_S-1-0701", "stop_name": "C(7호선)", "stop_lat": "37.5193", "stop_lon": "127.0632"},
			{"stop_id": "RS_ACC1_S-1-0702", "stop_name": "D(7호선)", "stop_lat": "37.5172", "stop_lon": "127.0712"},
			{"stop_id": "RS_1007", "stop_name": "용산(경의중앙선)", "stop_lat": "37.5299", "stop_lon": "126.9648"},
			{"stop_id": "RS_1009", "stop_name": "이촌", "stop_lat": "37.5225", "stop_lon": "126.9738"},
		},
	}
}

func pilotST(trip, at, stop, seq string) ktdb.Row {
	return ktdb.Row{"trip_id": trip, "arrival_time": at, "departure_time": at, "stop_id": stop, "stop_sequence": seq}
}

func TestBuild(t *testing.T) {
	// 서울교통공사 시각표에 파일럿이 가진 호선(3호선)의 열차가 없으면 검증에 걸려 빌드가 실패한다.
	t.Run("failed_build_keeps_previous_output_without_temp_file", func(t *testing.T) {
		out, _ := buildZip(t, inputs{buses: []BusRoute{sampleRoute()}})
		before, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		metro := &seoulmetro.Timetable{Trains: []seoulmetro.Train{
			{Line: "7", Day: "DAY", Code: "7006", Dir: "DOWN", Dest: "온수", Stops: []seoulmetro.StopTime{
				{Code: "0701", Dep: "05:39:00"}, {Code: "0702", Arr: "05:41:30"}}},
		}}
		if rep, err := Build(out, nil, pilotLines(), nil, metro, nil, nil, nil); err == nil {
			t.Fatalf("Build = %+v, nil, want error", rep)
		}
		if after, _ := os.ReadFile(out); !bytes.Equal(before, after) {
			t.Errorf("output changed by failed build: %d bytes, want previous %d bytes", len(after), len(before))
		}
		if _, err := os.Stat(out + ".tmp"); !os.IsNotExist(err) {
			t.Errorf("temp file stat = %v, want not exist", err)
		}
	})
	// 레일포털 역 파일에는 있는 노선(KJ)의 열차가 시각표에 없으면 파일럿 trip 을 대체할 수 없어 실패한다.
	t.Run("kric_timetable_missing_line_trains_fails", func(t *testing.T) {
		tt := &kric.Timetable{
			Lines: map[string]*kric.Line{"KJ": {Opr: "KR", Name: "경의중앙", Stations: []kric.Station{
				{Code: "K110", Name: "용산", Order: 1, Lat: 37.5299, Lon: 126.9648},
				{Code: "K111", Name: "이촌", Order: 2, Lat: 37.5225, Lon: 126.9738}}}},
		}
		out := filepath.Join(t.TempDir(), "g.zip")
		if rep, err := Build(out, nil, pilotLines(), nil, nil, tt, nil, nil); err == nil {
			t.Errorf("Build = %+v, nil, want error", rep)
		}
	})
}
