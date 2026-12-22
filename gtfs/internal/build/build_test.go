package build

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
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
	report, err := Build(out, in.buses, in.subway, in.entrances, in.metro, in.kric, in.rail, in.stations)
	if err != nil {
		t.Fatal(err)
	}
	return out, report
}

// zipText 는 zip 안 GTFS 파일 하나의 내용이다.
func zipText(t *testing.T, out, name string) string {
	t.Helper()
	zipReader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zipReader.Close()
	file, err := zipReader.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// zipNames 는 zip 안 파일 이름들이다(쓴 순서).
func zipNames(t *testing.T, out string) []string {
	t.Helper()
	zipReader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zipReader.Close()
	names := make([]string, len(zipReader.File))
	for i, file := range zipReader.File {
		names[i] = file.Name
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
			{
				Sequence:        "1",
				StationID:       "106000101",
				Name:            "A",
				Longitude:       "127.095",
				Latitude:        "37.586",
				SectionDistance: "0",
				SectionSpeed:    "0",
			},
			{
				Sequence:        "2",
				StationID:       "106000100",
				Name:            "B",
				Longitude:       "127.096",
				Latitude:        "37.589",
				SectionDistance: "360",
				SectionSpeed:    "36",
			},
			{
				Sequence:        "3",
				StationID:       "106000097",
				Name:            "C",
				Longitude:       "127.098",
				Latitude:        "37.592",
				SectionDistance: "500",
				SectionSpeed:    "0",
			},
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

// pilotLines 는 파일럿 3호선·경의중앙선 노선 하나씩이다.
func pilotLines() *ktdb.Subway {
	return &ktdb.Subway{
		Routes: []ktdb.Row{
			{"route_id": "RR_ACC1_S-1-03-1D", "route_short_name": "3호선", "route_long_name": "3호선<하행>"},
			{"route_id": "RR_ACC1_S-1-KJ-1D", "route_short_name": "경의중앙선", "route_long_name": "경의중앙선<하행>"}},
		Trips: []ktdb.Row{{"route_id": "RR_ACC1_S-1-03-1D", "trip_id": "P3"},
			{"route_id": "RR_ACC1_S-1-KJ-1D", "trip_id": "PKJ"}},
		StopTimes: []ktdb.Row{
			pilotStopTime("P3", "17:04:00", "RS_ACC1_S-1-0301", "1"), pilotStopTime("P3", "17:06:00", "RS_ACC1_S-1-0302", "2"),
			pilotStopTime("PKJ", "17:04:00", "RS_1007", "1"), pilotStopTime("PKJ", "17:06:00", "RS_1009", "2"),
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

func pilotStopTime(trip, at, stop, sequence string) ktdb.Row {
	return ktdb.Row{"trip_id": trip, "arrival_time": at, "departure_time": at, "stop_id": stop, "stop_sequence": sequence}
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
			{Line: "7", Day: "DAY", Code: "7006", Direction: "DOWN", Destination: "온수", Stops: []seoulmetro.StopTime{
				{Code: "0701", Departure: "05:39:00"}, {Code: "0702", Arrival: "05:41:30"}}},
		}}
		if report, err := Build(out, nil, pilotLines(), nil, metro, nil, nil, nil); err == nil {
			t.Fatalf("Build = %+v, nil, want error", report)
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
		timetable := &kric.Timetable{
			Lines: map[string]*kric.Line{"KJ": {Operator: "KR", Name: "경의중앙", Stations: []kric.Station{
				{Code: "K110", Name: "용산", Order: 1, Latitude: 37.5299, Longitude: 126.9648},
				{Code: "K111", Name: "이촌", Order: 2, Latitude: 37.5225, Longitude: 126.9738}}}},
		}
		out := filepath.Join(t.TempDir(), "g.zip")
		if report, err := Build(out, nil, pilotLines(), nil, nil, timetable, nil, nil); err == nil {
			t.Errorf("Build = %+v, nil, want error", report)
		}
	})
}
