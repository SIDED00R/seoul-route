// Package build 는 서울 버스 API 응답과 국가교통DB 도시철도를 합쳐 GTFS zip 을 만든다.
package build

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/geo"
	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// 버스 속도 폴백과 정차시간은 위치 표본으로 정한 초기값이며 시간대별 표본으로 재보정한다.
// MinSectionSpeedKMH: 구간속도(sectSpd)가 이 값 미만이면 결측으로 보고 FallbackSpeedKMH 를 쓴다. 출처: fetch 캐시의
// 구간속도와 정류장별 첫차 시각 대조. 캐시를 새로 받으면 다시 잰다.
const (
	FallbackSpeedKMH   = 18.0
	MinSectionSpeedKMH = 5.0
	DwellTrunkSeconds  = 38 // routeType 3 간선
	DwellBranchSeconds = 30 // routeType 4 지선. 미측정 유형(순환·인천·경기·심야 등)도 정류장 간격이 비슷해 이 값을 쓴다
	ServiceStart       = "20260101"
	ServiceEnd         = "20301231"
	BusAgencyID        = "A_SEOULBUS"
	SubwayAgencyID     = "A1" // 파일럿 agency.txt 의 값 그대로
)

// BusRoute 는 fetch 결과 한 노선분이다.
type BusRoute struct {
	Route seoulbus.Route
	Stops []seoulbus.Stop
	Path  []seoulbus.PathPoint // 노선 경로(getRoutePath). 없으면 그 노선은 shape 없이 정류장 사이를 직선으로 잇는다
}

type RouteReport struct {
	RouteID, Name     string
	TravelSeconds     int // 구간거리÷속도(+정차) 합, 왕복 전체
	Skipped           string
	DroppedDirections int // bbox 안 정류장이 2개 미만이라 뺀 방향 수
	// NoServiceDirections: 정류장별 첫차·막차로 좁힌 운행 시간대가 남지 않아 trip·shape·정류장 없이 뺀 방향 수
	NoServiceDirections int
	Shapes              int // 경로선(shape)을 만든 방향 수
	NoShapeDirections   int // 노선 경로가 없거나 정류장과 맞지 않아 shape 없이 둔 방향 수
	NoBoardingStops     int // 가상·미정차라 승하차 불가로 둔 정차(방향마다 셈)
	// NarrowedDirections: 정류장별 실제 첫차·막차에 맞춰 배차 운행 시간대를 좁힌 방향 수(busWindow)
	NarrowedDirections int
	SlowSections       int // 구간속도가 0 초과 MinSectionSpeedKMH 미만이라(결측 0 제외) FallbackSpeedKMH 로 계산한 구간
	CappedSections     int // 구간속도가 노선 종류별 상한(bus_speed.go)을 넘어 상한으로 계산한 구간
}

type Report struct {
	Routes          []RouteReport
	BusRouteCount   int
	BusStopCount    int
	SubwayTripCount int
	SubwayStopCount int
	PathwayCount    int // 역 구내 통로(pathways.txt): 출입구↔승강장 + 승강장 간 환승
	EntranceCount   int // 출입구(location_type=2) 행 수: OSM 출입구 + 승강장 좌표 출입구(폴백)
	// transfers.txt 행인데 부모역이 달라 통로가 안 생긴 수(행 단위, 양방향이면 2). 0 이 아니면 그 환승은 지상 도보로 계산된다
	UnpairedTransferCount        int
	FarPairCount                 int // transfers 값 없이 PathwayFallbackMaxMeters 를 넘어 통로를 안 만든 승강장 쌍(신촌 2호선↔경의중앙선)
	RealEntranceStationCount     int // OSM 출입구가 붙은 부모역
	FallbackEntranceStationCount int // OSM 출입구가 없어 승강장 좌표 출입구로 대신한 부모역(자식 2개 이상)
	NoEntrancePlatformCount      int // OSM 출입구 역인데 500m 안 출입구가 없어 통로 없이 고립되는 승강장. 0 이어야 한다
	StationCenterCount           int // 출입구 통로 거리를 OSM 역 노드 중심으로 잰 승강장(나머지는 승강장 좌표)
	MetroTripCount               int // 서울교통공사 시각표로 만든 1~9호선 trip
	MetroSkippedStopCount        int // 시각표 역 코드가 파일럿에 없어 뺀 정차
	MetroSkippedTripCount        int // 정차 2개 미만이라 뺀 시각표 열차
	PilotTripsReplacedCount      int // 시각표로 대체돼 버린 파일럿 trip
	MetroNameMatchedCount        int // 역 코드 대신 이름으로 찾은 정차(까치산 2호선)
	MetroNonMonotonicCount       int // 시각이 역행해 뺀 열차(9호선 토·일 심야 4편)
	MetroPassingCount            int // 급행 통과역 행으로 뺀 정차
	MetroNoTimeCount             int // 도착·출발 모두 결측이라 뺀 정차
	KRICLineCount                int // 레일포털 시각표로 대체한 노선 수(경의중앙·수인분당·경춘·공항철도·신분당 …)
	KRICTripCount                int // 레일포털 시각표로 만든 trip
	KRICSkippedStopCount         int // 파일럿 정차역에 붙이지 못해 뺀 정차
	KRICSkippedTripCount         int // 정차 2개 미만이라 뺀 열차
	KRICNearestMatchedCount      int // 이름이 달라 좌표(KRICNearestMeters 안)로 붙인 역
	KRICNonMonotonicCount        int // 시각이 역행해 뺀 열차
	KRICDuplicateRowCount        int // 같은 열차·같은 역 중복 행(뒤 것을 버림)
	BusShapeCount                int // 버스 shape 수(방향당 하나)
	BusNoShapeDirectionCount     int // shape 없이 둔 버스 방향 수
	BusNoBoardingStopCount       int // 가상·미정차라 승하차 불가로 둔 버스 정차(방향마다 셈)
	BusNarrowedDirectionCount    int // 정류장별 실제 첫차·막차로 배차 운행 시간대를 좁힌 버스 방향 수
	BusNoServiceDirectionCount   int // 좁힌 운행 시간대가 남지 않아 뺀 버스 방향 수
	RailShapeCount               int // 도시철도 shape 수(노선·정차 순서당 하나)
	RailStraightHopCount         int // 선로를 못 찾아 직선으로 이은 역 간 구간(노선·역 쌍 단위)
	RailNoShapeTripCount         int // shape 없이 둔 도시철도 trip
	LoopLinkCount                int // 순환 회차역(2호선 성수·6호선 응암)에서 이어 붙인 trip 쌍(block_id)
	LoopBlockCount               int // 그 block_id 수
	LoopUnpairedCount            int // 본선으로 회차역에 도착했지만 이어지는 출발이 없는 trip
	BusSlowSectionCount          int // 구간속도가 0 초과 MinSectionSpeedKMH 미만이라(결측 0 제외) FallbackSpeedKMH 로 계산한 버스 구간
	BusCappedSectionCount        int // 구간속도가 노선 종류별 상한을 넘어 상한으로 계산한 버스 구간(bus_speed.go)

	EntranceStraightMeanMeters float64 // 출입구↔승강장 쌍 평균 직선거리(승강장 좌표까지, m)
	EntranceWalkMeanMeters     float64 // 같은 쌍 평균 통로 거리(m). 직선 평균과 어긋나면 평균 걷기 상수를 다시 맞춘다
}

// Build 는 out 에 GTFS zip 을 쓴다. 실패하면 out 을 건드리지 않는다. subway 는 nil 이면 버스만 쓴다. entrances 는 OSM 지하철 출입구(없으면 nil).
// metro 는 서울교통공사 열차운행시각표(없으면 nil → 파일럿 1~9호선 trip 그대로), kricTimetable 은 레일포털 시각표(없으면 nil →
// 코레일·민자 노선 파일럿 trip 그대로). rail 은 OSM 노선 선로(없으면 nil → 도시철도 shape 없음). stations 는 OSM 역
// 노드(없으면 nil → 출입구 통로 거리를 승강장 좌표에서 잰다).
func Build(
	out string, buses []BusRoute, subway *ktdb.Subway, entrances []osm.Entrance, metro *seoulmetro.Timetable,
	kricTimetable *kric.Timetable, rail []osm.RailWay, stations []osm.Station,
) (*Report, error) {
	sources := sources{
		subway: subway, entrances: entrances, metro: metro, kricTimetable: kricTimetable,
		rail: rail, stations: stations,
		useMetro: subway != nil && metro != nil,
		useKRIC:  subway != nil && kricTimetable != nil && len(kricTimetable.Lines) > 0,
	}
	// 같은 디렉터리의 임시 파일에 쓰고 성공했을 때만 out 으로 바꾼다. 실패하면 out 은 그대로다.
	temporary := out + ".tmp"
	file, err := os.Create(temporary)
	if err != nil {
		return nil, err
	}
	zipWriter := zip.NewWriter(file)
	report, err := writeFeed(&writer{zipWriter: zipWriter}, buses, sources)
	if err != nil {
		zipWriter.Close()
		file.Close()
		os.Remove(temporary)
		return nil, err
	}
	if err := zipWriter.Close(); err != nil {
		file.Close()
		os.Remove(temporary)
		return nil, fmt.Errorf("zip 마무리 실패: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(temporary)
		return nil, fmt.Errorf("zip 파일 닫기 실패: %w", err)
	}
	if err := os.Rename(temporary, out); err != nil {
		os.Remove(temporary)
		return nil, fmt.Errorf("zip 교체 실패: %w", err)
	}
	return report, nil
}

// sources 는 Build 가 받은 도시철도 입력과 그중 어느 시각표로 파일럿 trip 을 대체할지.
type sources struct {
	subway        *ktdb.Subway
	entrances     []osm.Entrance
	metro         *seoulmetro.Timetable
	kricTimetable *kric.Timetable
	rail          []osm.RailWay
	stations      []osm.Station
	useMetro      bool // 서울교통공사 시각표로 1~9호선을 대체한다
	useKRIC       bool // 레일포털 시각표로 코레일·민자 노선을 대체한다
}

// kricLine 은 routeID 가 레일포털 시각표로 대체되는 노선이면 그 노선 코드, 아니면 "".
func (s sources) kricLine(routeID string) string {
	if !s.useKRIC {
		return ""
	}
	code := kricLineOf(routeID)
	if _, ok := s.kricTimetable.Lines[code]; !ok {
		return ""
	}
	return code
}

// feed 는 zip 에 쓰기 전까지 모으는 표의 행.
type feed struct {
	routes, trips, stopTimes, frequencies, shapes, stopRows [][]string
	// trip_id → block_id(순환 열차 이어 타기, loop_blocks.go)
	blocks map[string]string
}

// writeFeed 는 표를 모두 writer 에 쓴다. 표를 쓰는 순서가 zip 안의 파일 순서다.
func writeFeed(writer *writer, buses []BusRoute, sources sources) (*Report, error) {
	report := &Report{}
	writeAgencyAndCalendar(writer, sources)
	feed := &feed{routes: [][]string{}, trips: [][]string{}, stopTimes: [][]string{}, frequencies: [][]string{},
		shapes: [][]string{}}
	addBuses(feed, buses, report)
	if sources.subway != nil {
		if err := addSubway(writer, feed, sources, report); err != nil {
			return nil, err
		}
	}
	padRows(feed.trips, tripShapeColumn+1)
	padRows(feed.stopTimes, stopTimeDistanceColumn+1)
	if sources.subway != nil && sources.rail != nil {
		addRailShapes(feed, sources, report)
	}
	writeTables(writer, feed)
	if writer.err != nil {
		return nil, writer.err
	}
	return report, nil
}

func writeAgencyAndCalendar(writer *writer, sources sources) {
	agencies := [][]string{{BusAgencyID, "서울시 버스", "https://bus.go.kr", "Asia/Seoul"}}
	if sources.subway != nil {
		agencies = append(agencies, []string{SubwayAgencyID, "KTDB 도시철도 파일럿", "http://www.ktdb.go.kr/", "Asia/Seoul"})
	}
	if sources.useMetro {
		agencies = append(agencies, []string{MetroAgencyID, "서울교통공사", "http://www.seoulmetro.co.kr/", "Asia/Seoul"})
	}
	if sources.useKRIC {
		agencies = append(agencies, kricAgencies(sources.kricTimetable)...)
	}
	writer.writeTable("agency.txt", []string{"agency_id", "agency_name", "agency_url", "agency_timezone"}, agencies)
	calendar := [][]string{{"ALL", "1", "1", "1", "1", "1", "1", "1", ServiceStart, ServiceEnd}}
	if sources.useMetro || sources.useKRIC {
		calendar = append(calendar, metroCalendar()...)
	}
	satsun := sources.useKRIC && kricNeedsSatSun(sources.kricTimetable)
	if satsun {
		calendar = append(calendar, []string{"SATSUN", "0", "0", "0", "0", "0", "1", "1", ServiceStart, ServiceEnd})
	}
	writer.writeTable("calendar.txt",
		[]string{"service_id", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday",
			"start_date", "end_date"}, calendar)
	if sources.useMetro || sources.useKRIC {
		writer.writeTable("calendar_dates.txt", []string{"service_id", "date", "exception_type"},
			holidayCalendarDates(satsun))
	}
}

func addBuses(feed *feed, buses []BusRoute, report *Report) {
	stops := map[string][]string{}
	for _, bus := range buses {
		result := busRoute(bus, feed.routes, &feed.trips, &feed.stopTimes, &feed.frequencies, &feed.shapes, stops)
		report.Routes = append(report.Routes, result.report)
		report.BusShapeCount += result.report.Shapes
		report.BusNoShapeDirectionCount += result.report.NoShapeDirections
		report.BusNoBoardingStopCount += result.report.NoBoardingStops
		report.BusNarrowedDirectionCount += result.report.NarrowedDirections
		report.BusNoServiceDirectionCount += result.report.NoServiceDirections
		if result.report.Skipped == "" {
			report.BusSlowSectionCount += result.report.SlowSections
			report.BusCappedSectionCount += result.report.CappedSections
			feed.routes = result.routes
			report.BusRouteCount++
		}
	}
	report.BusStopCount = len(stops)

	feed.stopRows = make([][]string, 0, len(stops))
	for _, stop := range stops {
		feed.stopRows = append(feed.stopRows, append(stop, "", "")) // 버스 정류장은 부모역 없음
	}
	sort.Slice(feed.stopRows, func(i, j int) bool { return feed.stopRows[i][0] < feed.stopRows[j][0] })
}

func addSubway(writer *writer, feed *feed, sources sources, report *Report) error {
	pilotNames := addPilotRoutes(feed, sources)
	lineStopIDs := addPilotTrips(feed, sources, report)
	if sources.useKRIC {
		if err := addKRICTimetable(feed, sources, pilotNames, lineStopIDs, report); err != nil {
			return err
		}
	}
	if sources.useMetro {
		if err := addMetroTimetable(feed, sources, report); err != nil {
			return err
		}
	}
	addStations(writer, feed, sources, report)
	report.SubwayTripCount = len(sources.subway.Trips)
	report.SubwayStopCount = len(sources.subway.Stops)
	return nil
}

// addPilotRoutes 는 시각표로 대체되지 않는 파일럿 노선을 넣고, 레일포털로 대체되는 노선의 코드 → 파일럿 노선 이름을 돌려준다.
func addPilotRoutes(feed *feed, sources sources) map[string]string {
	pilotNames := map[string]string{}
	for _, row := range sources.subway.Routes {
		if sources.useMetro && metroReplacesRoute(row["route_id"]) {
			continue
		}
		if code := sources.kricLine(row["route_id"]); code != "" {
			if _, ok := pilotNames[code]; !ok {
				pilotNames[code] = row["route_short_name"]
			}
			continue
		}
		color := pilotColor(row["route_id"], row["route_short_name"])
		feed.routes = append(feed.routes, []string{row["route_id"], SubwayAgencyID, row["route_short_name"],
			row["route_long_name"], "1", color, textColor(color)})
	}
	return pilotNames
}

// addPilotTrips 는 시각표로 대체되지 않는 파일럿 trip 과 그 정차를 넣고, 레일포털로 대체되는 노선의 코드 → 파일럿 정차역 집합을 돌려준다.
func addPilotTrips(feed *feed, sources sources, report *Report) map[string]map[string]bool {
	replaced := map[string]bool{}   // 시각표로 대체되는 파일럿 trip
	tripLine := map[string]string{} // 대체되는 파일럿 trip → 노선 코드(정차역 수집용)
	for _, trip := range sources.subway.Trips {
		if sources.useMetro && metroReplacesRoute(trip["route_id"]) {
			replaced[trip["trip_id"]] = true
			continue
		}
		if code := sources.kricLine(trip["route_id"]); code != "" {
			replaced[trip["trip_id"]] = true
			tripLine[trip["trip_id"]] = code
			continue
		}
		feed.trips = append(feed.trips, []string{trip["route_id"], "ALL", trip["trip_id"], "", "0"})
	}
	lineStopIDs := map[string]map[string]bool{}
	for _, stopTime := range sources.subway.StopTimes {
		if replaced[stopTime["trip_id"]] {
			if code := tripLine[stopTime["trip_id"]]; code != "" {
				if lineStopIDs[code] == nil {
					lineStopIDs[code] = map[string]bool{}
				}
				lineStopIDs[code][stopTime["stop_id"]] = true
			}
			continue
		}
		feed.stopTimes = append(feed.stopTimes, []string{stopTime["trip_id"], stopTime["arrival_time"],
			stopTime["departure_time"], stopTime["stop_id"], stopTime["stop_sequence"]})
	}
	report.PilotTripsReplacedCount = len(replaced)
	return lineStopIDs
}

func addKRICTimetable(feed *feed, sources sources, pilotNames map[string]string, lineStopIDs map[string]map[string]bool,
	report *Report) error {
	stopRow := map[string]ktdb.Row{}
	for _, stop := range sources.subway.Stops {
		stopRow[stop["stop_id"]] = stop
	}
	pilotStops := map[string][]pilotStop{}
	for code, ids := range lineStopIDs {
		sorted := make([]string, 0, len(ids))
		for id := range ids {
			sorted = append(sorted, id)
		}
		sort.Strings(sorted) // 맵 순회 순서를 고정해 동점 후보 선택이 빌드마다 같게
		for _, id := range sorted {
			stop := stopRow[id]
			pilotStops[code] = append(pilotStops[code], pilotStop{ID: id, Name: stop["stop_name"],
				Latitude: parseFloat(stop["stop_lat"]), Longitude: parseFloat(stop["stop_lon"])})
		}
	}
	kricRows, kricTrains, kricStopTimes, statistics := kricRows(sources.kricTimetable, pilotStops, pilotNames)
	made := tripRoutes(kricTrains)
	for _, code := range sortedLineCodes(sources.kricTimetable) {
		if !made["K_"+code] {
			return fmt.Errorf("레일포털 시각표에 노선 %s 의 열차가 없다(파일럿 trip 을 대체할 수 없음)", code)
		}
	}
	feed.routes = append(feed.routes, kricRows...)
	feed.trips = append(feed.trips, kricTrains...)
	feed.stopTimes = append(feed.stopTimes, kricStopTimes...)
	report.KRICLineCount = len(sources.kricTimetable.Lines)
	report.KRICTripCount = statistics.Trips
	report.KRICSkippedStopCount, report.KRICSkippedTripCount = statistics.SkippedStops, statistics.SkippedTrips
	report.KRICNearestMatchedCount, report.KRICNonMonotonicCount = statistics.NearestMatched, statistics.NonMonotonic
	report.KRICDuplicateRowCount = sources.kricTimetable.DuplicateCount
	return nil
}

func addMetroTimetable(feed *feed, sources sources, report *Report) error {
	stopIDs := map[string]bool{}
	stopByName := map[string]string{}
	stopName := map[string]string{}
	for _, stop := range sources.subway.Stops {
		stopIDs[stop["stop_id"]] = true
		stopByName[stop["stop_name"]] = stop["stop_id"]
		stopName[stop["stop_id"]] = stop["stop_name"]
	}
	metroRows, metroTrains, metroStopTimes, metroStatistics := metroRows(sources.metro, stopIDs, stopByName)
	made := tripRoutes(metroTrains)
	for _, row := range sources.subway.Routes {
		if !metroReplacesRoute(row["route_id"]) {
			continue
		}
		line := row["route_id"][len(metroPilotPfx) : len(metroPilotPfx)+1]
		if !made["M_"+line] && !made["M_"+line+"_X"] {
			return fmt.Errorf("서울교통공사 시각표에 %s호선 열차가 없다(파일럿 trip 을 대체할 수 없음)", line)
		}
	}
	feed.routes = append(feed.routes, metroRows...)
	feed.trips = append(feed.trips, metroTrains...)
	feed.stopTimes = append(feed.stopTimes, metroStopTimes...)
	var statistics loopStatistics
	feed.blocks, statistics = loopBlocks(metroTrains, metroStopTimes, stopName)
	report.LoopLinkCount, report.LoopBlockCount = statistics.Links, statistics.Blocks
	report.LoopUnpairedCount = statistics.Unpaired
	report.MetroTripCount = metroStatistics.Trips
	report.MetroSkippedStopCount, report.MetroSkippedTripCount = metroStatistics.SkippedStops, metroStatistics.SkippedTrips
	report.MetroNameMatchedCount, report.MetroNonMonotonicCount = metroStatistics.NameMatched, metroStatistics.NonMonotonic
	report.MetroPassingCount, report.MetroNoTimeCount = sources.metro.PassingCount, sources.metro.NoTimeCount
	return nil
}

// addStations 는 승강장·부모역·출입구 행을 넣고 transfers.txt 와 pathways.txt 를 쓴다.
func addStations(writer *writer, feed *feed, sources sources, report *Report) {
	subway := sources.subway
	parents, parentOf := stationGroups(subway.Stops)
	for _, stop := range subway.Stops {
		feed.stopRows = append(feed.stopRows,
			[]string{stop["stop_id"], stop["stop_name"], stop["stop_lat"], stop["stop_lon"], "", parentOf[stop["stop_id"]]})
	}
	for _, parent := range parents {
		feed.stopRows = append(feed.stopRows, append(parent, "1", ""))
	}
	transferRows := [][]string{}
	for _, trip := range subway.Transfers {
		transferRows = append(transferRows,
			[]string{trip["from_stop_id"], trip["to_stop_id"], trip["transfer_type"], trip["min_transfer_time"]})
	}
	transferHeader := []string{"from_stop_id", "to_stop_id", "transfer_type", "min_transfer_time"}
	writer.writeTable("transfers.txt", transferHeader, transferRows)
	entranceRows, pathwayRows, statistics := stationPathways(subway.Stops, parents, parentOf, subway.Transfers,
		sources.entrances, sources.stations, lightRailStops(subway))
	feed.stopRows = append(feed.stopRows, entranceRows...)
	writer.writeTable("pathways.txt", []string{"pathway_id", "from_stop_id", "to_stop_id", "pathway_mode",
		"is_bidirectional", "traversal_time"}, pathwayRows)
	report.EntranceCount = len(entranceRows)
	report.PathwayCount = len(pathwayRows)
	report.UnpairedTransferCount = unpairedTransfers(subway.Transfers, parentOf)
	report.FarPairCount = statistics.FarPairs
	report.RealEntranceStationCount = statistics.RealEntranceStations
	report.FallbackEntranceStationCount = statistics.FallbackStations
	report.NoEntrancePlatformCount = statistics.NoEntrancePlatforms
	report.StationCenterCount = statistics.StationCenters
	if statistics.EntrancePairs > 0 {
		report.EntranceStraightMeanMeters = statistics.StraightSumMeters / float64(statistics.EntrancePairs)
		report.EntranceWalkMeanMeters = statistics.WalkSumMeters / float64(statistics.EntrancePairs)
	}
}

func addRailShapes(feed *feed, sources sources, report *Report) {
	routeNames := map[string]string{}
	for _, route := range feed.routes {
		routeNames[route[0]] = route[2]
	}
	stopAt := map[string]geo.Point{}
	for _, stop := range sources.subway.Stops {
		stopAt[stop["stop_id"]] = geo.Point{Latitude: parseFloat(stop["stop_lat"]), Longitude: parseFloat(stop["stop_lon"])}
	}
	railRows, statistics := railShapes(sources.rail, feed.trips, feed.stopTimes, routeNames, stopAt)
	feed.shapes = append(feed.shapes, railRows...)
	report.RailShapeCount, report.RailStraightHopCount = statistics.Shapes, statistics.StraightHops
	report.RailNoShapeTripCount = statistics.NoShapeTrips
}

func writeTables(writer *writer, feed *feed) {
	writer.writeTable("routes.txt",
		[]string{"route_id", "agency_id", "route_short_name", "route_long_name", "route_type", "route_color",
			"route_text_color"}, feed.routes)
	padRows(feed.trips, tripShapeColumn+2)
	for _, trip := range feed.trips {
		trip[tripShapeColumn+1] = feed.blocks[trip[tripIDColumn]]
	}
	writer.writeTable("trips.txt",
		[]string{"route_id", "service_id", "trip_id", "trip_headsign", "direction_id", "shape_id", "block_id"},
		feed.trips)
	padRows(feed.stopTimes, 8) // 승하차 열(pickup_type·drop_off_type)은 버스만 채운다
	writer.writeTable("stop_times.txt",
		[]string{"trip_id", "arrival_time", "departure_time", "stop_id", "stop_sequence", "shape_dist_traveled",
			"pickup_type", "drop_off_type"}, feed.stopTimes)
	if len(feed.shapes) > 0 {
		writer.writeTable("shapes.txt",
			[]string{"shape_id", "shape_pt_lat", "shape_pt_lon", "shape_pt_sequence", "shape_dist_traveled"}, feed.shapes)
	}
	writer.writeTable("frequencies.txt", []string{"trip_id", "start_time", "end_time", "headway_secs", "exact_times"},
		feed.frequencies)
	writer.writeTable("stops.txt",
		[]string{"stop_id", "stop_name", "stop_lat", "stop_lon", "location_type", "parent_station"}, feed.stopRows)
}

// tripRoutes 는 trips 행([route_id, …])에 나온 route_id 집합.
func tripRoutes(trips [][]string) map[string]bool {
	out := map[string]bool{}
	for _, trip := range trips {
		out[trip[0]] = true
	}
	return out
}

type busResult struct {
	routes [][]string
	report RouteReport
}

// busRoute 는 노선 하나를 routes/trips/stop_times/frequencies 행으로 바꾼다.
// 회차 지점이 있으면 상행(`_T0`)·하행(`_T1`)으로 나누고, 없으면 접미사 없이 한 방향이다.
// 방향마다 trip 은 `_T` 하나다: 방향 첫 정류장 00:00:00 기준 상대시각 + frequencies(첫차~막차를 정류장별 실제
// 첫차·막차에 맞춰 좁힌 시간대(busWindow), exact_times=1). 시간대가 남지 않는 방향은 trip·shape·정류장 없이 뺀다.
// exact_times=0 이면 OTP 2.10 이 승차마다 배차간격 전체를 대기로 더한다(출발 위상과 무관, 실측).
// exact_times=1 은 첫차부터 배차간격 격자로 출발하는 고정 시간표로 다뤄 대기가 위상에 따라 0~배차간격이 된다.
// GTFS 의 frequencies end_time 은 배타적이고 OTP 2.10 도 `< end` 로 비교하므로 막차 시각 자체의 출발은 생성되지 않는다.
// 막차는 frequencies 의 end_time 으로만 표현한다. 막차 1회를 절대시각 stop_times 로 따로 두는 trip 은 OTP 2.10 이
// frequencies 가 있는 패턴에서 경로 탐색에 쓰지 않아(실측) 만들지 않는다.
// 가상·미정차 지점(busNoBoarding)은 승하차 불가(pickup_type·drop_off_type 1).
func busRoute(bus BusRoute, routes [][]string, trips, stopTimes, frequencies, shapes *[][]string,
	stops map[string][]string) busResult {
	route := bus.Route
	report := RouteReport{RouteID: route.ID, Name: route.Name}
	line := busLine{bus: bus, routeID: "B_" + route.ID, report: &report,
		trips: trips, stopTimes: stopTimes, frequencies: frequencies, shapes: shapes, stops: stops}
	if report.Skipped = line.readService(); report.Skipped != "" {
		return busResult{routes, report}
	}
	color := busColor(route.Type)
	routes = append(routes, []string{line.routeID, BusAgencyID, route.Name,
		route.StartName + " ~ " + route.EndName, "3", color, textColor(color)})
	line.times = busTravelTimes(bus, &report)
	report.TravelSeconds = line.times[len(line.times)-1]
	line.pathPoints = busPathPoints(bus.Path)
	if len(line.pathPoints) >= 2 {
		line.pathCumulative = geo.Cumulative(line.pathPoints)
		line.matches = matchBusStops(line.pathPoints, line.pathCumulative, bus.Stops)
	}
	directions := busDirections(bus)
	for _, direction := range directions {
		line.addDirection(direction)
	}
	// 전 방향이 빠지면 노선 자체를 제외
	switch {
	case report.DroppedDirections == len(directions):
		report.Skipped = "서울 bbox 안 정류장 2개 미만"
	case report.DroppedDirections+report.NoServiceDirections == len(directions):
		report.Skipped = "정류장별 첫차·막차로 좁힌 운행 시간대 없음"
	}
	return busResult{routes, report}
}

// busLine 은 busRoute 가 노선 하나를 행으로 바꾸는 동안 방향끼리 같이 쓰는 값.
type busLine struct {
	bus            BusRoute
	routeID        string
	term           int   // 배차간격(분)
	first, last    int   // 기점 첫차·막차(초). 막차가 자정을 넘기면 24시간을 더한 값
	times          []int // 기점부터 정류장까지 누적 소요(초)
	pathPoints     []geo.Point
	pathCumulative []float64
	matches        []busStopMatch
	report         *RouteReport

	trips, stopTimes, frequencies, shapes *[][]string
	stops                                 map[string][]string
}

// readService 는 배차간격과 첫차·막차를 읽는다. 노선을 뺄 사유가 있으면 그 사유를, 없으면 "" 을 돌려준다.
func (l *busLine) readService() string {
	route := l.bus.Route
	l.term, _ = strconv.Atoi(strings.TrimSpace(route.TermMinutes))
	first, err1 := parseClockSeconds(route.FirstBus)
	last, err2 := parseClockSeconds(route.LastBus)
	switch {
	case len(l.bus.Stops) < 2:
		return "정류장 2개 미만"
	case l.term <= 0:
		return "배차간격 없음"
	case err1 != nil || err2 != nil:
		return "첫차/막차 시각 파싱 실패"
	case first == last:
		// API 는 첫차·막차를 모르면 둘 다 자정(…000000)으로 준다(실측 82노선, 전부 00:00:00). 24시간 운행이 아니다.
		return "첫차·막차 시각 없음"
	}
	if last < first { // 막차가 자정 넘김
		last += 24 * 3600
	}
	l.first, l.last = first, last
	return ""
}

// busTravelTimes 는 기점부터 정류장까지 누적 소요(초). 전 구간으로 계산한다 — bbox 밖 정류장을 기록에서 빼도 그 구간의
// 주행시간은 이어져야 한다.
func busTravelTimes(bus BusRoute, report *RouteReport) []int {
	times := make([]int, len(bus.Stops))
	for i, stop := range bus.Stops {
		if i == 0 {
			continue
		}
		distance, _ := strconv.Atoi(strings.TrimSpace(stop.SectionDistance))
		kmh, slow, capped := busSectionKMH(stop.SectionSpeed, bus.Route.Type)
		if slow {
			report.SlowSections++
		}
		if capped {
			report.CappedSections++
		}
		times[i] = times[i-1] + int(float64(distance)/(kmh*1000/3600)+0.5) + dwellSeconds(bus.Route.Type)
	}
	return times
}

// busDirection 은 노선의 한 방향: 정류장 from~to, trip 접미사, direction_id, 행선지.
type busDirection struct {
	from, to   int
	suffix, id string
	headsign   string
}

// busDirections 는 회차 지점(transYn=Y)에서 상행(기점→회차)·하행(회차→종점)으로 나눈다.
// 회차가 없거나 양 끝이면 한 방향(접미사 없음).
func busDirections(bus BusRoute) []busDirection {
	k := -1
	for i, stop := range bus.Stops {
		if strings.TrimSpace(stop.TurnaroundFlag) == "Y" {
			k = i
			break
		}
	}
	if k > 0 && k < len(bus.Stops)-1 {
		return []busDirection{
			{0, k, "0", "0", bus.Stops[k].Name},
			{k, len(bus.Stops) - 1, "1", "1", bus.Route.EndName},
		}
	}
	return []busDirection{{0, len(bus.Stops) - 1, "", "0", bus.Route.EndName}}
}

// addDirection 은 방향 하나의 trip·frequencies·shape·stop_times 행을 덧붙인다.
func (l *busLine) addDirection(direction busDirection) {
	var inside []int // 서울 bbox 안의 정류장만 기록한다
	for i := direction.from; i <= direction.to; i++ {
		if insideBBox(l.bus.Stops[i]) {
			inside = append(inside, i)
		}
	}
	if len(inside) < 2 {
		l.report.DroppedDirections++
		return
	}
	relative, offset, start, end := l.serviceWindow(inside)
	// 운행 시간대가 남지 않으면 그 방향은 trip·shape·정류장 없이 뺀다.
	if start >= end {
		l.report.NoServiceDirections++
		return
	}
	if start > l.first+offset || end < l.last+offset {
		l.report.NarrowedDirections++
	}
	tripID := l.routeID + "_T" + direction.suffix
	shapeID := ""
	shapePoints, shapeDists, hasShape := busShape(l.pathPoints, l.pathCumulative, l.matches, l.bus.Stops, inside)
	if hasShape {
		shapeID = "BSH_" + l.bus.Route.ID + "_" + direction.id
		*l.shapes = append(*l.shapes, shapeRows(shapeID, shapePoints)...)
		l.report.Shapes++
	} else {
		l.report.NoShapeDirections++
		shapeDists = nil
	}
	*l.trips = append(*l.trips, []string{l.routeID, "ALL", tripID, direction.headsign, direction.id, shapeID})
	*l.frequencies = append(*l.frequencies,
		[]string{tripID, formatTime(start), formatTime(end), strconv.Itoa(l.term * 60), "1"})
	l.addStopTimes(tripID, inside, relative, shapeDists)
}

// serviceWindow 는 방향의 기록 정류장(inside)별 상대시각 relative, 기점에서 첫 기록 정류장까지의 소요 off, frequencies
// 운행 시간대 start~end 를 돌려준다.
func (l *busLine) serviceWindow(inside []int) (relative []int, offset, start, end int) {
	// 기점 출발 후 이 방향의 첫 기록 정류장까지 걸리는 시간. bbox 클리핑으로 앞이 잘리면 회차지가 아니라
	// 첫 안쪽 정류장이 기준이다 — OTP 는 배차 trip 의 첫 stop_time 을 0 으로 정규화하므로(실측 441번: 누적
	// 53분 18초가 사라져 04:20 출발) frequencies 시작도 그만큼 늦춰야 실제 통과 시각과 맞는다.
	offset = l.times[inside[0]]
	relative = make([]int, len(inside))
	begin, lastTimes := make([]int, len(inside)), make([]int, len(inside))
	beginOK, lastOK := make([]bool, len(inside)), make([]bool, len(inside))
	for position, i := range inside {
		relative[position] = l.times[i] - offset
		begin[position], beginOK[position] = busStopClock(l.bus.Stops[i].BeginTime, l.first)
		lastTimes[position], lastOK[position] = busStopClock(l.bus.Stops[i].LastTime, l.first)
	}
	start, end = busWindow(l.first, l.last, offset, relative, begin, lastTimes, beginOK, lastOK)
	return relative, offset, start, end
}

// addStopTimes 는 방향 하나의 정차 행과 처음 보는 정류장 행을 덧붙인다. shapeDists 가 nil 이면 shape 가 없는 방향이다.
func (l *busLine) addStopTimes(tripID string, inside, relative []int, shapeDists []float64) {
	for position, i := range inside {
		stop := l.bus.Stops[i]
		distance := ""
		if shapeDists != nil {
			distance = formatDistance(shapeDists[position])
		}
		stopID := "BS_" + strings.TrimSpace(stop.StationID)
		if _, ok := l.stops[stopID]; !ok {
			l.stops[stopID] = []string{stopID, stop.Name, strings.TrimSpace(stop.Latitude), strings.TrimSpace(stop.Longitude)}
		}
		seq := strconv.Itoa(i + 1)
		pickupDropOff := "" // pickup_type·drop_off_type: 비우면 0(승하차 가능)
		if busNoBoarding(stop.Name) {
			pickupDropOff = "1"
			l.report.NoBoardingStops++
		}
		*l.stopTimes = append(*l.stopTimes, []string{tripID, formatTime(relative[position]),
			formatTime(relative[position]), stopID, seq, distance, pickupDropOff, pickupDropOff})
	}
}

// 서울 OSM 추출 bbox(otp/extract_seoul.py, backend route.MinLon 등과 같은 값). 밖의 정류장은 도로망이 없어
// OTP 빌드에서 IsolatedStop 이 되므로 stop_times 에 넣지 않는다(실측).
const (
	BBoxMinLongitude, BBoxMinLatitude, BBoxMaxLongitude, BBoxMaxLatitude = 126.70, 37.38, 127.25, 37.75
)

func insideBBox(stop seoulbus.Stop) bool {
	longitude, err1 := strconv.ParseFloat(strings.TrimSpace(stop.Longitude), 64)
	latitude, err2 := strconv.ParseFloat(strings.TrimSpace(stop.Latitude), 64)
	if err1 != nil || err2 != nil {
		return false
	}
	return longitude >= BBoxMinLongitude && longitude <= BBoxMaxLongitude && latitude >= BBoxMinLatitude &&
		latitude <= BBoxMaxLatitude
}

// dwellSeconds 는 노선유형(API routeType)별 정류장 정차시간. 근거는 파일 머리 상수 주석.
func dwellSeconds(routeType string) int {
	switch strings.TrimSpace(routeType) {
	case "3":
		return DwellTrunkSeconds
	case "1", "2", "6": // 공항·마을·광역: 실측 초과가 0 이하이거나(마을·광역) 정류장이 드물다(공항)
		return 0
	default:
		return DwellBranchSeconds
	}
}

// parseClockSeconds 는 "20260912041000" 에서 04:10:00 을 초로 돌려준다.
func parseClockSeconds(text string) (int, error) {
	text = strings.TrimSpace(text)
	if len(text) != 14 {
		return 0, fmt.Errorf("시각 형식 아님: %q", text)
	}
	hours, err1 := strconv.Atoi(text[8:10])
	minutes, err2 := strconv.Atoi(text[10:12])
	seconds, err3 := strconv.Atoi(text[12:14])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, fmt.Errorf("시각 형식 아님: %q", text)
	}
	return hours*3600 + minutes*60 + seconds, nil
}

func formatTime(seconds int) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds%3600/60, seconds%60)
}

type writer struct {
	zipWriter *zip.Writer
	err       error
}

func (w *writer) writeTable(name string, header []string, rows [][]string) {
	if w.err != nil {
		return
	}
	var entry io.Writer
	entry, w.err = w.zipWriter.Create(name)
	if w.err != nil {
		return
	}
	writer := csv.NewWriter(entry)
	writer.UseCRLF = false
	if w.err = writer.Write(header); w.err != nil {
		return
	}
	if w.err = writer.WriteAll(rows); w.err != nil {
		return
	}
	w.err = writer.Error()
}
