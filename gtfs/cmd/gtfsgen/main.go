// gtfsgen: 서울 운영 GTFS 생성기. 입력과 변환 규칙은 docs/gtfs-generator.md.
//
//	gtfsgen fetch             서울 버스 API 응답을 gtfs/cache/ 에 받는다(있으면 건너뜀). 한도에 걸리면 다음 날 다시 실행
//	gtfsgen fetch -budget N   캐시를 두고 기능마다 N건까지 다시 받는다(월간 갱신용)
//	gtfsgen build             캐시와 otp/data 의 도시철도 자료 → gtfs/out/seoul-gtfs.zip
//
// 키는 .env 의 DATA_GO_KR_KEY. 키·URL 은 출력하지 않는다.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/gtfs/internal/build"
	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gtfsgen fetch [-budget N] | build")
		os.Exit(2)
	}
	root, err := findRepositoryRoot()
	if err != nil {
		fail(err)
	}
	cache := filepath.Join(root, "gtfs", "cache")
	switch os.Args[1] {
	case "fetch":
		flags := flag.NewFlagSet("fetch", flag.ExitOnError)
		budget := flags.Int("budget", 0, "양수면 노선 목록을 새로 받고 정류장·경로를 기능마다 이만큼까지 다시 받는다")
		_ = flags.Parse(os.Args[2:]) // ExitOnError 라 잘못된 인자면 여기서 끝난다
		if *budget < 0 || flags.NArg() > 0 {
			fail(errors.New("사용법: gtfsgen fetch [-budget N] (N 은 양수, 0 이면 캐시 없는 노선만)"))
		}
		key, err := readEnvironmentFileKey(filepath.Join(root, ".env"), "DATA_GO_KR_KEY")
		if err != nil {
			fail(err)
		}
		if *budget > 0 {
			fail(seoulbus.RefreshWithinBudget(seoulbus.New(key, cache), *budget, os.Stdout))
		} else {
			fail(fetch(seoulbus.New(key, cache)))
		}
	case "build":
		fail(buildAll(root, cache))
	default:
		fail(fmt.Errorf("unknown command %q", os.Args[1]))
	}
}

// fetch 는 캐시에 없는 노선 목록·정류장·노선 경로를 받는다. 하루 한도를 넘긴 조회는 노선마다 HTTP 401 로 실패하고 나머지는
// 계속 받으며, 게이트웨이 한도 오류(ErrQuota)면 그 자리에서 멈춘다. 하나라도 못 받았으면 오류로 끝난다.
func fetch(client *seoulbus.Client) error {
	routes, err := client.AllRoutes()
	if err != nil {
		return err
	}
	done := 0
	for _, route := range routes {
		if client.Cached("stops_" + route.ID + ".json") {
			done++
		}
	}
	fmt.Printf("노선 %d개, 정류장 캐시 %d개 보유\n", len(routes), done)
	failedStops, err := fetchEach(routes, "정류장", func(id string) error { _, err := client.StopsByRoute(id); return err })
	if err != nil {
		return err
	}
	failedPaths, err := fetchEach(routes, "경로", func(id string) error { _, err := client.RoutePath(id); return err })
	if err != nil {
		return err
	}
	if failedStops+failedPaths > 0 {
		return fmt.Errorf("정류장 %d개, 경로 %d개를 받지 못함. 내일 다시 fetch 하면 이어서 받는다", failedStops, failedPaths)
	}
	fmt.Println("fetch 완료")
	return nil
}

// fetchEach 는 노선마다 call 로 label(정류장·경로)을 받고 받지 못한 노선 수를 돌려준다.
func fetchEach(routes []seoulbus.Route, label string, call func(id string) error) (failed int, err error) {
	start := time.Now()
	for i, route := range routes {
		if err := call(route.ID); err != nil {
			if errors.Is(err, seoulbus.ErrQuota) {
				fmt.Printf("한도 도달: %s %d/%d 노선 캐시됨. 내일 다시 fetch 하면 이어서 받는다.\n", label, i-failed, len(routes))
				return failed, err
			}
			fmt.Printf("  %s(%s) %s: %v\n", route.Name, route.ID, label, err)
			failed++
		}
		if (i+1)%100 == 0 {
			fmt.Printf("  %s %d/%d (%s)\n", label, i+1, len(routes), time.Since(start).Round(time.Second))
		}
	}
	return failed, nil
}

func buildAll(root, cache string) error {
	buses, err := loadBuses(cache)
	if err != nil {
		return err
	}
	data := filepath.Join(root, "otp", "data")
	if buses, err = addAreaBuses(data, buses); err != nil {
		return err
	}
	subway, err := loadPilot(data)
	if err != nil {
		return err
	}
	outputDirectory := filepath.Join(root, "gtfs", "out")
	if err := os.MkdirAll(outputDirectory, 0o755); err != nil {
		return err
	}
	out := filepath.Join(outputDirectory, "seoul-gtfs.zip")
	entrances, stations, err := loadStationNodes(data)
	if err != nil {
		return err
	}
	metro, kricTimetable, err := loadTimetables(data)
	if err != nil {
		return err
	}
	// OSM 노선 선로(otp/extract_rail.py 산출). 없으면 도시철도는 역 사이를 직선으로 잇는다.
	rail, err := osm.LoadRailWays(filepath.Join(data, "rail-ways.csv"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/rail-ways.csv 없음 — 도시철도 shape 없이 생성 (python otp/extract_rail.py)")
	} else if err != nil {
		return err
	}
	report, err := build.Build(out, buses, subway, entrances, metro, kricTimetable, rail, stations)
	if err != nil {
		return err
	}
	printReport(report, out)
	return nil
}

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
	if missing > 0 {
		fmt.Printf("경고: 정류장 캐시 없는 노선 %d개 제외 (fetch 미완)\n", missing)
	}
	if noPath > 0 {
		fmt.Printf("경고: 노선 경로 캐시 없는 노선 %d개 — 그 노선은 정류장 사이를 직선으로 잇는다 (fetch 미완)\n", noPath)
	}
	return buses, nil
}

// addAreaBuses 는 경기도와 인천의 버스 노선(otp/fetch_gyeonggi_buses.py, otp/fetch_incheon_buses.py 산출)을 더한다.
func addAreaBuses(data string, seoulBuses []build.BusRoute) ([]build.BusRoute, error) {
	var areaBuses []build.BusRoute
	for _, name := range []string{"gyeonggi", "incheon"} {
		routes, err := build.LoadBusRoutes(filepath.Join(data, name+"-buses.jsonl"))
		if errors.Is(err, os.ErrNotExist) {
			fmt.Printf("경고: otp/data/%s-buses.jsonl 없음 — 그 지역 버스 없이 생성 (python otp/fetch_%s_buses.py)\n", name, name)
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
	return subway, nil
}

// loadStationNodes 는 OSM 출입구(otp/extract_entrances.py 산출)와 역 노드(otp/extract_stations.py 산출)를 읽는다.
// 출입구가 없으면 승강장 좌표 출입구로 폴백하고, 역 노드가 없으면 출입구 통로 거리를 승강장 좌표에서 잰다.
func loadStationNodes(data string) ([]osm.Entrance, []osm.Station, error) {
	entrances, err := osm.LoadEntrances(filepath.Join(data, "subway-entrances.csv"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/subway-entrances.csv 없음 — 승강장 좌표 출입구로 생성 (python otp/extract_entrances.py)")
	} else if err != nil {
		return nil, nil, err
	}
	stations, err := osm.LoadStations(filepath.Join(data, "subway-stations.csv"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/subway-stations.csv 없음 — 출입구 통로 거리를 승강장 좌표에서 잼 (python otp/extract_stations.py)")
	} else if err != nil {
		return nil, nil, err
	}
	return entrances, stations, nil
}

// loadTimetables 는 서울교통공사 열차운행시각표(otp/fetch_metro_timetable.py 산출)와 레일포털 시각표
// (otp/fetch_kric_timetable.py 산출)를 읽는다. 없는 쪽은 nil 이고 그 노선은 파일럿 trip 그대로다.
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
		fmt.Println("경고: otp/data/seoul-metro-timetable.csv 없음 — 1~9호선은 파일럿 시간표 (python otp/fetch_metro_timetable.py)")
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
		fmt.Println("경고: otp/data/kric-timetable.csv 없음 — 코레일·민자 노선은 파일럿 시간표 (python otp/fetch_kric_timetable.py)")
	} else {
		return nil, nil, err
	}
	return metro, kricTimetable, nil
}

func printReport(report *build.Report, out string) {
	skipped := 0
	for _, routeReport := range report.Routes {
		if routeReport.Skipped != "" {
			skipped++
			fmt.Printf("  제외 %s(%s): %s\n", routeReport.Name, routeReport.RouteID, routeReport.Skipped)
		}
	}
	fmt.Printf(
		"버스 노선 %d (제외 %d), 정류장 %d | 도시철도 파일럿 trip %d(시각표로 대체 %d), 시각표 trip %d(빠진 정차 %d, "+
			"빠진 열차 %d, 이름으로 찾은 정차 %d, 시각 역행으로 뺀 열차 %d, 급행 통과역 %d, 시각 없는 정차 %d, "+
			"회송 열차 %d), 역 %d, 출입구 %d(OSM 출입구 붙은 역 %d, 승강장 좌표 폴백 %d, 출입구 통로 없는 승강장 %d, OSM 역 노드를 중심으로 쓴 승강장 %d), "+
			"통로 %d(부모역이 갈려 빠진 환승 %d, 거리 상한으로 뺀 쌍 %d) | 레일포털 노선 %d, trip %d(빠진 정차 %d, 빠진 열차 %d, "+
			"좌표로 붙인 역 %d, 시각 역행으로 뺀 열차 %d, 중복 행 %d, 급행 통과역 %d) | shape 버스 %d(없는 방향 %d), 도시철도 %d(선로를 못 찾은 "+
			"역 간 구간 %d, shape 없는 trip %d) → %s\n",
		report.BusRouteCount, skipped, report.BusStopCount, report.SubwayTripCount, report.PilotTripsReplacedCount,
		report.MetroTripCount, report.MetroSkippedStopCount, report.MetroSkippedTripCount,
		report.MetroNameMatchedCount, report.MetroNonMonotonicCount, report.MetroPassingCount,
		report.MetroNoTimeCount, report.MetroDeadheadCount, report.SubwayStopCount,
		report.EntranceCount, report.RealEntranceStationCount, report.FallbackEntranceStationCount,
		report.NoEntrancePlatformCount, report.StationCenterCount,
		report.PathwayCount, report.UnpairedTransferCount, report.FarPairCount,
		report.KRICLineCount, report.KRICTripCount, report.KRICSkippedStopCount, report.KRICSkippedTripCount,
		report.KRICNearestMatchedCount, report.KRICNonMonotonicCount, report.KRICDuplicateRowCount, report.KRICPassingCount,
		report.BusShapeCount, report.BusNoShapeDirectionCount,
		report.RailShapeCount, report.RailStraightHopCount, report.RailNoShapeTripCount, out,
	)
	printStationChanges(report)
	fmt.Printf("출입구 통로 평균: 승강장 좌표까지 직선 %.1fm, 통로 거리 %.1fm(어긋나면 platform_center.go 평균 걷기 상수 재보정)\n",
		report.EntranceStraightMeanMeters, report.EntranceWalkMeanMeters)
	fmt.Printf(
		"버스 승하차 불가 정차 %d(가상·미정차, 방향마다 셈) | 정류장별 실제 첫차·막차로 운행 시간대를 좁힌 방향 %d | "+
			"시간대가 남지 않아 뺀 방향 %d | 구간속도가 낮아 폴백 속도로 계산한 구간 %d | 구간속도가 상한을 넘어 상한으로 계산한 구간 %d\n",
		report.BusNoBoardingStopCount, report.BusNarrowedDirectionCount, report.BusNoServiceDirectionCount,
		report.BusSlowSectionCount, report.BusCappedSectionCount,
	)
	fmt.Printf("순환 회차역(2호선 성수·6호선 응암) 이어 타기 trip 쌍 %d(block %d) | 이어지는 출발이 없는 회차역 도착 %d\n",
		report.LoopLinkCount, report.LoopBlockCount, report.LoopUnpairedCount)
}

func printStationChanges(report *build.Report) {
	printStations("시각표에서 새로 넣은 역", report.NewStations)
	printStations("시각표 이름으로 고친 역", report.RenamedStations)
	printStations("환승역이라 이름을 그대로 둔 역", report.KeptStationNames)
	printStations("경고: 위치를 몰라 넣지 못한 역", report.UnplacedStations)
}

func printStations(label string, names []string) {
	if len(names) > 0 {
		fmt.Printf("%s %d곳: %s\n", label, len(names), strings.Join(names, ", "))
	}
}

func readEnvironmentFileKey(path, name string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf(".env 없음: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, name+"=") {
			value := strings.TrimSpace(strings.TrimPrefix(line, name+"="))
			if strings.Contains(value, "%") { // 공공데이터포털 Encoding 키면 디코딩해 url.Values 인코딩에 맡긴다
				if decoded, err := url.QueryUnescape(value); err == nil {
					value = decoded
				}
			}
			if value == "" {
				return "", fmt.Errorf("%s 가 비어 있다", name)
			}
			return value, nil
		}
	}
	return "", fmt.Errorf("%s 가 .env 에 없다", name)
}

// findRepositoryRoot 는 실행 위치에서 위로 올라가며 공개 설정 예시(.env.example)가 있는 저장소 루트를 찾는다.
func findRepositoryRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, ".env.example")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("레포 루트(.env.example)를 찾지 못했다")
		}
		directory = parent
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}
