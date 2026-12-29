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
	// otp/bus/bus_routes.py 가 쓰는 열 이름이다.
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
	t.Run("route_in_both_sources_uses_area_data_only_without_seoul_service", checkMergeBusRoutesPicksSource)
	t.Run("unboardable_routes_dropped", checkMergeBusRoutesUnboardableDropped)
}

func checkMergeBusRoutesPicksSource(t *testing.T) {
	seoulStop := seoulbus.Stop{StationID: "100000001", Latitude: "37.500000", Longitude: "127.000000"}
	knownIncheonStop := seoulbus.Stop{
		StationID: "165000001", Number: "미정차", Latitude: "37.400000", Longitude: "126.700000"}
	unknownIncheonStop := seoulbus.Stop{
		StationID: "165000002", Number: "미정차", Latitude: "37.400000", Longitude: "126.700000"}
	correctStop := seoulbus.Stop{StationID: "165000001", Latitude: "37.402800", Longitude: "126.700900"}
	path := []seoulbus.PathPoint{{Latitude: "37.400000", Longitude: "126.700000"}}
	areaPath := []seoulbus.PathPoint{{Latitude: "37.410000", Longitude: "126.710000"}}
	seoulRoute := BusRoute{Route: seoulbus.Route{ID: "100100001"},
		Stops: []seoulbus.Stop{seoulStop, knownIncheonStop, unknownIncheonStop}, Path: path}
	incheonRoute := BusRoute{Route: seoulbus.Route{ID: "165000100", Name: "서울 API",
		FirstBus: "20260101050000", LastBus: "20260101230000", TermMinutes: "10"},
		Stops: []seoulbus.Stop{unknownIncheonStop, unknownIncheonStop}, Path: path}
	sameRoute := BusRoute{Route: seoulbus.Route{ID: "165000100", Name: "인천 자료"}, Stops: []seoulbus.Stop{correctStop},
		Path: areaPath}
	noTermRoute := BusRoute{Route: seoulbus.Route{ID: "200000223", Name: "배차가 0인 서울 API",
		FirstBus: "20260101050000", LastBus: "20260101230000", TermMinutes: "0"},
		Stops: []seoulbus.Stop{seoulStop, seoulStop}, Path: path}
	termRoute := BusRoute{Route: seoulbus.Route{ID: "200000223", Name: "배차가 있는 경기 자료", TermMinutes: "60"},
		Stops: []seoulbus.Stop{seoulStop, seoulStop}, Path: areaPath}
	newRoute := BusRoute{Route: seoulbus.Route{ID: "200000085"}, Stops: []seoulbus.Stop{correctStop}}

	got := MergeBusRoutes([]BusRoute{seoulRoute, incheonRoute, noTermRoute}, []BusRoute{sameRoute, termRoute, newRoute})

	shiftedStop := unknownIncheonStop
	shiftedStop.Latitude, shiftedStop.Longitude = "37.402785", "126.700797"
	want := []BusRoute{
		{Route: seoulRoute.Route, Stops: []seoulbus.Stop{seoulStop, correctStop, unknownIncheonStop}, Path: path},
		{Route: incheonRoute.Route, Stops: []seoulbus.Stop{shiftedStop, shiftedStop}, Path: path, AreaPath: areaPath},
		termRoute,
		newRoute,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MergeBusRoutes =\n%+v\nwant\n%+v", got, want)
	}
}

func checkMergeBusRoutesUnboardableDropped(t *testing.T) {
	route := func(id, name string) BusRoute { return BusRoute{Route: seoulbus.Route{ID: id, Name: name}} }
	seoulRoutes := []BusRoute{route("100100001", "271"), route("200000001", "M4102(예약)성남"), route("241000820", "8147고양")}
	areaRoutes := []BusRoute{route("200000002", "P9401(출근)광주"), route("200000003", "시흥광역콜버스"),
		route("200000004", "수원MDRT"), route("200000005", "202(학통등교)"), route("200000006", "통학1(하교)"),
		route("200000007", "학생04"), route("200000008", "70(출근)김포")}
	var got []string
	for _, merged := range MergeBusRoutes(seoulRoutes, areaRoutes) {
		got = append(got, merged.Route.Name)
	}
	if want := []string{"271", "70(출근)김포"}; !reflect.DeepEqual(got, want) {
		t.Errorf("MergeBusRoutes = %v, want %v", got, want)
	}
}
