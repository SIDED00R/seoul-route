package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SIDED00R/seoul-route/gtfs/internal/build"
	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// loadBuses 는 캐시에 정류장이 있는 버스 노선을 읽는다.
func loadBuses(cache string) ([]build.BusRoute, error) {
	client := seoulbus.New("", cache) // 캐시 전용. 키 없이 API 를 부르면 실패하므로 캐시가 완전해야 한다.
	routes, err := client.AllRoutes()
	if err != nil {
		return nil, fmt.Errorf("노선 목록을 읽지 못함(캐시가 없으면 먼저 fetch): %w", err)
	}
	var buses []build.BusRoute
	missing, noPath := 0, 0
	for _, route := range routes {
		if !client.Cached("stops_" + route.ID + ".json") {
			missing++
			continue
		}
		stops, err := client.StopsByRoute(route.ID)
		if err != nil {
			return nil, err
		}
		var path []seoulbus.PathPoint
		if client.Cached("path_" + route.ID + ".json") {
			if path, err = client.RoutePath(route.ID); err != nil {
				return nil, err
			}
		} else {
			noPath++
		}
		buses = append(buses, build.BusRoute{Route: route, Stops: stops, Path: path})
	}
	// "… 캐시 없는 노선 N개" 는 deploy/refresh/checks.py 의 find_missing_bus_caches 가 읽는다.
	if missing > 0 {
		fmt.Printf("경고: 정류장 캐시 없는 노선 %d개 제외 (fetch 미완)\n", missing)
	}
	if noPath > 0 {
		fmt.Printf("경고: 노선 경로 캐시 없는 노선 %d개 — 그 노선은 정류장 사이를 직선으로 잇는다 (fetch 미완)\n", noPath)
	}
	return buses, nil
}

// addAreaBuses 는 경기도와 인천의 버스 노선(otp/bus/fetch_gyeonggi_buses.py, otp/bus/fetch_incheon_buses.py 산출)을 더한다.
func addAreaBuses(data string, seoulBuses []build.BusRoute) ([]build.BusRoute, error) {
	var areaBuses []build.BusRoute
	for _, name := range []string{"gyeonggi", "incheon"} {
		routes, err := build.LoadBusRoutes(filepath.Join(data, name+"-buses.jsonl"))
		if errors.Is(err, os.ErrNotExist) {
			fmt.Printf("경고: otp/data/%s-buses.jsonl 없음 — 그 지역 버스 없이 생성 (cd otp && python -m bus.fetch_%s_buses)\n",
				name, name)
		} else if err != nil {
			return nil, err
		}
		areaBuses = append(areaBuses, routes...)
	}
	return build.MergeBusRoutes(seoulBuses, areaBuses), nil
}

// loadPilot 은 국가교통DB 도시철도 파일럿을 읽는다. 디렉터리가 없으면 nil 이다(버스만 생성).
func loadPilot(data string) (*ktdb.Subway, error) {
	pilot := filepath.Join(data, "202503_GTFS_DataSet")
	if _, err := os.Stat(pilot); errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: 파일럿 디렉터리 없음 — 버스만 생성")
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	fmt.Println("도시철도: 국가교통DB 파일럿 로드 중 (stop_times 1.4GB 2회 스캔)")
	subway, err := ktdb.Load(pilot, build.ServiceBoundingBox)
	if err != nil {
		return nil, err
	}
	if len(subway.CoordinateFixMissed) > 0 {
		fmt.Printf("경고: 파일럿 좌표 보정 %d개를 적용하지 않음 — 원본에 그 stop 이 없거나 좌표가 다르다"+
			"(internal/ktdb/stop_coordinate_fixes.go): %v\n", len(subway.CoordinateFixMissed), subway.CoordinateFixMissed)
	}
	if len(subway.WalkedTransferMissed) > 0 {
		fmt.Printf("경고: 걸어 잰 환승 시간 %d개를 넣지 않음 — 원본 transfers.txt 에 그 짝이 없다"+
			"(internal/ktdb/walked_transfers.csv): %v\n", len(subway.WalkedTransferMissed), subway.WalkedTransferMissed)
	}
	return subway, nil
}

// loadStationNodes 는 OSM 출입구(otp/osm/extract_entrances.py 산출)와 역 노드(otp/osm/extract_stations.py 산출)를 읽는다.
// 출입구가 없으면 승강장 좌표 출입구로 폴백하고, 역 노드가 없으면 출입구 통로 거리를 승강장 좌표에서 잰다.
func loadStationNodes(data string) ([]osm.Entrance, []osm.Station, error) {
	entrances, err := osm.LoadEntrances(filepath.Join(data, "subway-entrances.csv"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/subway-entrances.csv 없음 — 승강장 좌표 출입구로 생성 (cd otp && python -m osm.extract_entrances)")
	} else if err != nil {
		return nil, nil, err
	}
	stations, err := osm.LoadStations(filepath.Join(data, "subway-stations.csv"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/subway-stations.csv 없음 — 출입구 통로 거리를 승강장 좌표에서 잼 (cd otp && python -m osm.extract_stations)")
	} else if err != nil {
		return nil, nil, err
	}
	return entrances, stations, nil
}

// loadTimetables 는 서울교통공사 열차운행시각표(otp/rail/fetch_metro_timetable.py 산출)와 레일포털 시각표
// (otp/rail/fetch_kric_timetable.py 산출)를 읽는다. 없는 쪽은 nil 이고 그 노선은 파일럿 trip 그대로다.
func loadTimetables(data string) (*seoulmetro.Timetable, *kric.Timetable, error) {
	var metro *seoulmetro.Timetable
	metroCSV := filepath.Join(data, "seoul-metro-timetable.csv")
	if _, err := os.Stat(metroCSV); err == nil {
		fmt.Println("도시철도: 서울교통공사 열차운행시각표 로드 중")
		metro, err = seoulmetro.Load(metroCSV)
		if err != nil {
			return nil, nil, err
		}
	} else if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/seoul-metro-timetable.csv 없음 — 1~9호선은 파일럿 시간표 " +
			"(cd otp && python -m rail.fetch_metro_timetable)")
	} else {
		return nil, nil, err
	}
	var kricTimetable *kric.Timetable
	kricPath := filepath.Join(data, "kric-timetable.csv")
	if _, err := os.Stat(kricPath); err == nil {
		fmt.Println("도시철도: 레일포털 코레일·민자 노선 시각표 로드 중")
		kricTimetable, err = kric.Load(filepath.Join(data, "kric-stations.csv"), kricPath)
		if err != nil {
			return nil, nil, err
		}
	} else if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/kric-timetable.csv 없음 — 코레일·민자 노선은 파일럿 시간표 (cd otp && python -m rail.fetch_kric_timetable)")
	} else {
		return nil, nil, err
	}
	return metro, kricTimetable, nil
}
