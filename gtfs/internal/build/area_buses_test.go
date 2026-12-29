package build

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

func TestLoadBusRoutes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "buses.jsonl")
	// otp/bus_routes.py 가 쓰는 열 이름이다.
	line := `{"route":{"busRouteId":"200000085","busRouteNm":"98","routeType":"8","stStationNm":"가","edStationNm":"나",` +
		`"firstBusTm":"20260101050000","lastBusTm":"20260101230000","term":"10"},` +
		`"stops":[{"seq":"1","station":"203000395","stationNm":"가","gpsX":"127.0","gpsY":"37.3","fullSectDist":"0",` +
		`"sectSpd":"15","beginTm":"05:00","lastTm":"23:00","transYn":"N"}],` +
		`"path":[{"no":"1","gpsX":"127.0","gpsY":"37.3"}]}` + "\n"
	if err := os.WriteFile(path, []byte(line+line), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBusRoutes(path)
	want := BusRoute{
		Route: seoulbus.Route{ID: "200000085", Name: "98", Type: "8", StartName: "가", EndName: "나",
			FirstBus: "20260101050000", LastBus: "20260101230000", TermMinutes: "10"},
		Stops: []seoulbus.Stop{{Sequence: "1", StationID: "203000395", Name: "가", Longitude: "127.0", Latitude: "37.3",
			SectionDistance: "0", SectionSpeed: "15", BeginTime: "05:00", LastTime: "23:00", TurnaroundFlag: "N"}},
		Path: []seoulbus.PathPoint{{Sequence: "1", Longitude: "127.0", Latitude: "37.3"}},
	}
	if err != nil || !reflect.DeepEqual(got, []BusRoute{want, want}) {
		t.Fatalf("LoadBusRoutes = %+v, %v; want 2 x %+v", got, err, want)
	}
}

func TestMergeBusRoutes(t *testing.T) {
	seoulStop := seoulbus.Stop{StationID: "100000001", Latitude: "37.500000", Longitude: "127.000000"}
	knownIncheonStop := seoulbus.Stop{StationID: "165000001", Latitude: "37.400000", Longitude: "126.700000"}
	unknownIncheonStop := seoulbus.Stop{StationID: "165000002", Latitude: "37.400000", Longitude: "126.700000"}
	correctStop := seoulbus.Stop{StationID: "165000001", Latitude: "37.402800", Longitude: "126.700900"}
	seoulRoute := BusRoute{Route: seoulbus.Route{ID: "100100001"},
		Stops: []seoulbus.Stop{seoulStop, knownIncheonStop, unknownIncheonStop},
		Path:  []seoulbus.PathPoint{{Latitude: "37.500000", Longitude: "127.000000"}}}
	incheonRoute := BusRoute{Route: seoulbus.Route{ID: "165000100", Name: "서울 API"},
		Path: []seoulbus.PathPoint{{Latitude: "37.400000", Longitude: "126.700000"}, {Latitude: "", Longitude: "126.7"}}}
	sameRoute := BusRoute{Route: seoulbus.Route{ID: "165000100", Name: "인천 자료"}, Stops: []seoulbus.Stop{correctStop}}
	newRoute := BusRoute{Route: seoulbus.Route{ID: "200000085"}, Stops: []seoulbus.Stop{correctStop}}

	got := MergeBusRoutes([]BusRoute{seoulRoute, incheonRoute}, []BusRoute{sameRoute, newRoute})

	shiftedStop := seoulbus.Stop{StationID: "165000002", Latitude: "37.402785", Longitude: "126.700797"}
	want := []BusRoute{
		{Route: seoulRoute.Route, Stops: []seoulbus.Stop{seoulStop, correctStop, shiftedStop}, Path: seoulRoute.Path},
		{Route: incheonRoute.Route, Stops: []seoulbus.Stop{},
			Path: []seoulbus.PathPoint{{Latitude: "37.402785", Longitude: "126.700797"}, {Latitude: "", Longitude: "126.7"}}},
		newRoute,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MergeBusRoutes =\n%+v\nwant\n%+v", got, want)
	}
}
