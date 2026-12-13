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

// 버스 속도 폴백과 정차시간은 2026-09-12 위치 표본으로 정한 초기값이며 시간대별 표본으로 재보정한다.
// MinSectionSpeedKMH: 구간속도(sectSpd)가 이 값 미만이면 결측으로 보고 FallbackSpeedKMH 를 쓴다. 출처: fetch 캐시
// 2026-09-30 — 정류장 행 88,835개 중 1~4km/h 534개, 그중 직전 행과 이 행의 beginTm 이 둘 다 있는 354개의 292개는 API 첫차
// 시각 차이가 5분 이하. 캐시를 새로 받으면 다시 잰다.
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
	Routes       []RouteReport
	NBusRoutes   int
	NBusStops    int
	NSubwayTrips int
	NSubwayStops int
	NPathways    int // 역 구내 통로(pathways.txt): 출입구↔승강장 + 승강장 간 환승
	NEntrances   int // 출입구(location_type=2) 행 수: OSM 출입구 + 승강장 좌표 출입구(폴백)
	// transfers.txt 행인데 부모역이 달라 통로가 안 생긴 수(행 단위, 양방향이면 2). 0 이 아니면 그 환승은 지상 도보로 계산된다
	NUnpairedTransfers        int
	NFarPairs                 int // transfers 값 없이 PathwayFallbackMaxMeters 를 넘어 통로를 안 만든 승강장 쌍(신촌 2호선↔경의중앙선)
	NRealEntranceStations     int // OSM 출입구가 붙은 부모역
	NFallbackEntranceStations int // OSM 출입구가 없어 승강장 좌표 출입구로 대신한 부모역(자식 2개 이상)
	NNoEntrancePlatforms      int // OSM 출입구 역인데 500m 안 출입구가 없어 통로 없이 고립되는 승강장. 0 이어야 한다
	NStationCenters           int // 출입구 통로 거리를 OSM 역 노드 중심으로 잰 승강장(나머지는 승강장 좌표)
	NMetroTrips               int // 서울교통공사 시각표로 만든 1~9호선 trip
	NMetroSkippedStops        int // 시각표 역 코드가 파일럿에 없어 뺀 정차
	NMetroSkippedTrips        int // 정차 2개 미만이라 뺀 시각표 열차
	NPilotTripsReplaced       int // 시각표로 대체돼 버린 파일럿 trip
	NMetroNameMatched         int // 역 코드 대신 이름으로 찾은 정차(까치산 2호선)
	NMetroNonMonotonic        int // 시각이 역행해 뺀 열차(9호선 토·일 심야 4편)
	NMetroPassing             int // 급행 통과역 행으로 뺀 정차
	NMetroNoTime              int // 도착·출발 모두 결측이라 뺀 정차
	NKricLines                int // 레일포털 시각표로 대체한 노선 수(경의중앙·수인분당·경춘·공항철도·신분당 …)
	NKricTrips                int // 레일포털 시각표로 만든 trip
	NKricSkippedStops         int // 파일럿 정차역에 붙이지 못해 뺀 정차
	NKricSkippedTrips         int // 정차 2개 미만이라 뺀 열차
	NKricNearestMatched       int // 이름이 달라 좌표(KricNearestMeters 안)로 붙인 역
	NKricNonMonotonic         int // 시각이 역행해 뺀 열차
	NKricDupRows              int // 같은 열차·같은 역 중복 행(뒤 것을 버림)
	NBusShapes                int // 버스 shape 수(방향당 하나)
	NBusNoShapeDirections     int // shape 없이 둔 버스 방향 수
	NBusNoBoardingStops       int // 가상·미정차라 승하차 불가로 둔 버스 정차(방향마다 셈)
	NBusNarrowedDirections    int // 정류장별 실제 첫차·막차로 배차 운행 시간대를 좁힌 버스 방향 수
	NBusNoServiceDirections   int // 좁힌 운행 시간대가 남지 않아 뺀 버스 방향 수
	NRailShapes               int // 도시철도 shape 수(노선·정차 순서당 하나)
	NRailStraightHops         int // 선로를 못 찾아 직선으로 이은 역 간 구간(노선·역 쌍 단위)
	NRailNoShapeTrips         int // shape 없이 둔 도시철도 trip
	NLoopLinks                int // 순환 회차역(2호선 성수·6호선 응암)에서 이어 붙인 trip 쌍(block_id)
	NLoopBlocks               int // 그 block_id 수
	NLoopUnpaired             int // 본선으로 회차역에 도착했지만 이어지는 출발이 없는 trip
	NBusSlowSections          int // 구간속도가 0 초과 MinSectionSpeedKMH 미만이라(결측 0 제외) FallbackSpeedKMH 로 계산한 버스 구간
	NBusCappedSections        int // 구간속도가 노선 종류별 상한을 넘어 상한으로 계산한 버스 구간(bus_speed.go)

	EntranceStraightMeanMeters float64 // 출입구↔승강장 쌍 평균 직선거리(승강장 좌표까지, m)
	EntranceWalkMeanMeters     float64 // 같은 쌍 평균 통로 거리(m). 직선 평균과 어긋나면 평균 걷기 상수를 다시 맞춘다
}

// Build 는 out 에 GTFS zip 을 쓴다. 실패하면 out 을 건드리지 않는다. subway 는 nil 이면 버스만 쓴다. entrances 는 OSM 지하철 출입구(없으면 nil).
// metro 는 서울교통공사 열차운행시각표(없으면 nil → 파일럿 1~9호선 trip 그대로), kricTT 는 레일포털 시각표(없으면 nil →
// 코레일·민자 노선 파일럿 trip 그대로). rail 은 OSM 노선 선로(없으면 nil → 도시철도 shape 없음). stations 는 OSM 역
// 노드(없으면 nil → 출입구 통로 거리를 승강장 좌표에서 잰다).
func Build(out string, buses []BusRoute, subway *ktdb.Subway, entrances []osm.Entrance,
	metro *seoulmetro.Timetable, kricTT *kric.Timetable, rail []osm.RailWay, stations []osm.Station) (*Report, error) {
	rep := &Report{}
	// 같은 디렉터리의 임시 파일에 쓰고 성공했을 때만 out 으로 바꾼다. 실패하면 out 은 그대로다.
	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	closed := false
	zw := zip.NewWriter(f)
	// 조기 반환 경로의 핸들·임시 파일 정리. 성공 경로는 아래에서 명시적으로 닫는다.
	defer func() {
		if !closed {
			zw.Close()
			f.Close()
			os.Remove(tmp)
		}
	}()

	w := &writer{zw: zw}
	agencies := [][]string{{BusAgencyID, "서울시 버스", "https://bus.go.kr", "Asia/Seoul"}}
	if subway != nil {
		agencies = append(agencies, []string{SubwayAgencyID, "KTDB 도시철도 파일럿", "http://www.ktdb.go.kr/", "Asia/Seoul"})
	}
	useMetro := subway != nil && metro != nil
	if useMetro {
		agencies = append(agencies, []string{MetroAgencyID, "서울교통공사", "http://www.seoulmetro.co.kr/", "Asia/Seoul"})
	}
	useKric := subway != nil && kricTT != nil && len(kricTT.Lines) > 0
	if useKric {
		agencies = append(agencies, kricAgencies(kricTT)...)
	}
	w.table("agency.txt", []string{"agency_id", "agency_name", "agency_url", "agency_timezone"}, agencies)
	calendar := [][]string{{"ALL", "1", "1", "1", "1", "1", "1", "1", ServiceStart, ServiceEnd}}
	if useMetro || useKric {
		calendar = append(calendar, metroCalendar()...)
	}
	satsun := useKric && kricNeedsSatSun(kricTT)
	if satsun {
		calendar = append(calendar, []string{"SATSUN", "0", "0", "0", "0", "0", "1", "1", ServiceStart, ServiceEnd})
	}
	w.table("calendar.txt",
		[]string{"service_id", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday",
			"start_date", "end_date"}, calendar)
	if useMetro || useKric {
		w.table("calendar_dates.txt", []string{"service_id", "date", "exception_type"}, holidayCalendarDates(satsun))
	}

	routes := [][]string{}
	trips := [][]string{}
	stopTimes := [][]string{}
	freqs := [][]string{}
	shapes := [][]string{}
	stops := map[string][]string{}
	for _, b := range buses {
		rr := busRoute(b, routes, &trips, &stopTimes, &freqs, &shapes, stops)
		rep.Routes = append(rep.Routes, rr.report)
		rep.NBusShapes += rr.report.Shapes
		rep.NBusNoShapeDirections += rr.report.NoShapeDirections
		rep.NBusNoBoardingStops += rr.report.NoBoardingStops
		rep.NBusNarrowedDirections += rr.report.NarrowedDirections
		rep.NBusNoServiceDirections += rr.report.NoServiceDirections
		if rr.report.Skipped == "" {
			rep.NBusSlowSections += rr.report.SlowSections
			rep.NBusCappedSections += rr.report.CappedSections
			routes = rr.routes
			rep.NBusRoutes++
		}
	}
	rep.NBusStops = len(stops)

	stopRows := make([][]string, 0, len(stops))
	for _, s := range stops {
		stopRows = append(stopRows, append(s, "", "")) // 버스 정류장은 부모역 없음
	}
	sort.Slice(stopRows, func(i, j int) bool { return stopRows[i][0] < stopRows[j][0] })

	var blocks map[string]string // trip_id → block_id(순환 열차 이어 타기, loop_blocks.go)
	if subway != nil {
		replaced := map[string]bool{}             // 시각표로 대체되는 파일럿 trip
		kricLine := func(routeID string) string { // 레일포털 시각표로 대체되는 노선이면 그 코드
			if !useKric {
				return ""
			}
			code := kricLineOf(routeID)
			if _, ok := kricTT.Lines[code]; !ok {
				return ""
			}
			return code
		}
		pilotNames := map[string]string{}
		for _, r := range subway.Routes {
			if useMetro && metroReplacesRoute(r["route_id"]) {
				continue
			}
			if code := kricLine(r["route_id"]); code != "" {
				if _, ok := pilotNames[code]; !ok {
					pilotNames[code] = r["route_short_name"]
				}
				continue
			}
			c := pilotColor(r["route_id"], r["route_short_name"])
			routes = append(routes, []string{r["route_id"], SubwayAgencyID, r["route_short_name"], r["route_long_name"],
				"1", c, textColor(c)})
		}
		tripLine := map[string]string{} // 대체되는 파일럿 trip → 노선 코드(정차역 수집용)
		for _, t := range subway.Trips {
			if useMetro && metroReplacesRoute(t["route_id"]) {
				replaced[t["trip_id"]] = true
				continue
			}
			if code := kricLine(t["route_id"]); code != "" {
				replaced[t["trip_id"]] = true
				tripLine[t["trip_id"]] = code
				continue
			}
			trips = append(trips, []string{t["route_id"], "ALL", t["trip_id"], "", "0"})
		}
		lineStopIDs := map[string]map[string]bool{}
		for _, st := range subway.StopTimes {
			if replaced[st["trip_id"]] {
				if code := tripLine[st["trip_id"]]; code != "" {
					if lineStopIDs[code] == nil {
						lineStopIDs[code] = map[string]bool{}
					}
					lineStopIDs[code][st["stop_id"]] = true
				}
				continue
			}
			stopTimes = append(stopTimes,
				[]string{st["trip_id"], st["arrival_time"], st["departure_time"], st["stop_id"], st["stop_sequence"]})
		}
		rep.NPilotTripsReplaced = len(replaced)
		if useKric {
			stopRow := map[string]ktdb.Row{}
			for _, s := range subway.Stops {
				stopRow[s["stop_id"]] = s
			}
			pilotStops := map[string][]pilotStop{}
			for code, ids := range lineStopIDs {
				sorted := make([]string, 0, len(ids))
				for id := range ids {
					sorted = append(sorted, id)
				}
				sort.Strings(sorted) // 맵 순회 순서를 고정해 동점 후보 선택이 빌드마다 같게
				for _, id := range sorted {
					s := stopRow[id]
					pilotStops[code] = append(pilotStops[code],
						pilotStop{ID: id, Name: s["stop_name"], Lat: parseF(s["stop_lat"]), Lon: parseF(s["stop_lon"])})
				}
			}
			kr, kt, kst, ks := kricRows(kricTT, pilotStops, pilotNames)
			made := tripRoutes(kt)
			for _, code := range sortedLineCodes(kricTT) {
				if !made["K_"+code] {
					return nil, fmt.Errorf("레일포털 시각표에 노선 %s 의 열차가 없다(파일럿 trip 을 대체할 수 없음)", code)
				}
			}
			routes = append(routes, kr...)
			trips = append(trips, kt...)
			stopTimes = append(stopTimes, kst...)
			rep.NKricLines = len(kricTT.Lines)
			rep.NKricTrips, rep.NKricSkippedStops, rep.NKricSkippedTrips = ks.Trips, ks.SkippedStops, ks.SkippedTrips
			rep.NKricNearestMatched, rep.NKricNonMonotonic, rep.NKricDupRows = ks.NearestMatched, ks.NonMonotonic, kricTT.NDup
		}
		if useMetro {
			stopIDs := map[string]bool{}
			stopByName := map[string]string{}
			for _, s := range subway.Stops {
				stopIDs[s["stop_id"]] = true
				stopByName[s["stop_name"]] = s["stop_id"]
			}
			mr, mt, mst, ms := metroRows(metro, stopIDs, stopByName)
			made := tripRoutes(mt)
			for _, r := range subway.Routes {
				if !metroReplacesRoute(r["route_id"]) {
					continue
				}
				line := r["route_id"][len(metroPilotPfx) : len(metroPilotPfx)+1]
				if !made["M_"+line] && !made["M_"+line+"_X"] {
					return nil, fmt.Errorf("서울교통공사 시각표에 %s호선 열차가 없다(파일럿 trip 을 대체할 수 없음)", line)
				}
			}
			routes = append(routes, mr...)
			trips = append(trips, mt...)
			stopTimes = append(stopTimes, mst...)
			stopName := map[string]string{}
			for _, s := range subway.Stops {
				stopName[s["stop_id"]] = s["stop_name"]
			}
			var ls loopStats
			blocks, ls = loopBlocks(mt, mst, stopName)
			rep.NLoopLinks, rep.NLoopBlocks, rep.NLoopUnpaired = ls.Links, ls.Blocks, ls.Unpaired
			rep.NMetroTrips, rep.NMetroSkippedStops, rep.NMetroSkippedTrips = ms.Trips, ms.SkippedStops, ms.SkippedTrips
			rep.NMetroNameMatched, rep.NMetroNonMonotonic = ms.NameMatched, ms.NonMonotonic
			rep.NMetroPassing, rep.NMetroNoTime = metro.NPassing, metro.NNoTime
		}
		parents, parentOf := stationGroups(subway.Stops)
		for _, s := range subway.Stops {
			stopRows = append(stopRows,
				[]string{s["stop_id"], s["stop_name"], s["stop_lat"], s["stop_lon"], "", parentOf[s["stop_id"]]})
		}
		for _, p := range parents {
			stopRows = append(stopRows, append(p, "1", ""))
		}
		tr := [][]string{}
		for _, t := range subway.Transfers {
			tr = append(tr, []string{t["from_stop_id"], t["to_stop_id"], t["transfer_type"], t["min_transfer_time"]})
		}
		w.table("transfers.txt", []string{"from_stop_id", "to_stop_id", "transfer_type", "min_transfer_time"}, tr)
		enRows, pw, st := stationPathways(subway.Stops, parents, parentOf, subway.Transfers, entrances, stations,
			lightRailStops(subway))
		stopRows = append(stopRows, enRows...)
		w.table("pathways.txt",
			[]string{"pathway_id", "from_stop_id", "to_stop_id", "pathway_mode", "is_bidirectional", "traversal_time"}, pw)
		rep.NEntrances = len(enRows)
		rep.NPathways = len(pw)
		rep.NUnpairedTransfers = unpairedTransfers(subway.Transfers, parentOf)
		rep.NFarPairs = st.FarPairs
		rep.NRealEntranceStations = st.RealEntranceStns
		rep.NFallbackEntranceStations = st.FallbackStns
		rep.NNoEntrancePlatforms = st.NoEntrancePlatforms
		rep.NStationCenters = st.StationCenters
		if st.EntrancePairs > 0 {
			rep.EntranceStraightMeanMeters = st.StraightSumMeters / float64(st.EntrancePairs)
			rep.EntranceWalkMeanMeters = st.WalkSumMeters / float64(st.EntrancePairs)
		}
		rep.NSubwayTrips = len(subway.Trips)
		rep.NSubwayStops = len(subway.Stops)
	}

	padRows(trips, tripShapeCol+1)
	padRows(stopTimes, stDistCol+1)
	if subway != nil && rail != nil {
		routeNames := map[string]string{}
		for _, r := range routes {
			routeNames[r[0]] = r[2]
		}
		stopAt := map[string]geo.Point{}
		for _, s := range subway.Stops {
			stopAt[s["stop_id"]] = geo.Point{Lat: parseF(s["stop_lat"]), Lon: parseF(s["stop_lon"])}
		}
		railRows, rs := railShapes(rail, trips, stopTimes, routeNames, stopAt)
		shapes = append(shapes, railRows...)
		rep.NRailShapes, rep.NRailStraightHops, rep.NRailNoShapeTrips = rs.Shapes, rs.StraightHops, rs.NoShapeTrips
	}

	w.table("routes.txt",
		[]string{"route_id", "agency_id", "route_short_name", "route_long_name", "route_type", "route_color",
			"route_text_color"}, routes)
	padRows(trips, tripShapeCol+2)
	for _, t := range trips {
		t[tripShapeCol+1] = blocks[t[tripIDCol]]
	}
	w.table("trips.txt",
		[]string{"route_id", "service_id", "trip_id", "trip_headsign", "direction_id", "shape_id", "block_id"}, trips)
	padRows(stopTimes, 8) // 승하차 열(pickup_type·drop_off_type)은 버스만 채운다
	w.table("stop_times.txt",
		[]string{"trip_id", "arrival_time", "departure_time", "stop_id", "stop_sequence", "shape_dist_traveled",
			"pickup_type", "drop_off_type"}, stopTimes)
	if len(shapes) > 0 {
		w.table("shapes.txt",
			[]string{"shape_id", "shape_pt_lat", "shape_pt_lon", "shape_pt_sequence", "shape_dist_traveled"}, shapes)
	}
	w.table("frequencies.txt", []string{"trip_id", "start_time", "end_time", "headway_secs", "exact_times"}, freqs)
	w.table("stops.txt", []string{"stop_id", "stop_name", "stop_lat", "stop_lon", "location_type", "parent_station"},
		stopRows)
	if w.err != nil {
		return nil, w.err
	}
	closed = true
	if err := zw.Close(); err != nil {
		f.Close()
		os.Remove(tmp)
		return nil, fmt.Errorf("zip 마무리 실패: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return nil, fmt.Errorf("zip 파일 닫기 실패: %w", err)
	}
	if err := os.Rename(tmp, out); err != nil {
		os.Remove(tmp)
		return nil, fmt.Errorf("zip 교체 실패: %w", err)
	}
	return rep, nil
}

// tripRoutes 는 trips 행([route_id, …])에 나온 route_id 집합.
func tripRoutes(trips [][]string) map[string]bool {
	out := map[string]bool{}
	for _, t := range trips {
		out[t[0]] = true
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
// exact_times=0 이면 OTP 2.10 이 승차마다 배차간격 전체를 대기로 더한다(출발 위상과 무관, 실측 2026-09-12).
// exact_times=1 은 첫차부터 배차간격 격자로 출발하는 고정 시간표로 다뤄 대기가 위상에 따라 0~배차간격이 된다.
// GTFS 의 frequencies end_time 은 배타적이고 OTP 2.10 도 `< end` 로 비교하므로 막차 시각 자체의 출발은 생성되지 않는다.
// 막차는 frequencies 의 end_time 으로만 표현한다. 막차 1회를 절대시각 stop_times 로 따로 두는 trip 은 OTP 2.10 이
// frequencies 가 있는 패턴에서 경로 탐색에 쓰지 않아(실측 2026-09-30: 143번 22:10·101번 23:01 막차가 한 번도 경로에
// 안 나옴) 만들지 않는다.
// 가상·미정차 지점(busNoBoarding)은 승하차 불가(pickup_type·drop_off_type 1).
func busRoute(b BusRoute, routes [][]string, trips, stopTimes, freqs, shapes *[][]string,
	stops map[string][]string) busResult {
	r := b.Route
	rep := RouteReport{RouteID: r.ID, Name: r.Name}
	term, _ := strconv.Atoi(strings.TrimSpace(r.TermMinutes))
	first, e1 := hhmmss(r.FirstBus)
	last, e2 := hhmmss(r.LastBus)
	switch {
	case len(b.Stops) < 2:
		rep.Skipped = "정류장 2개 미만"
	case term <= 0:
		rep.Skipped = "배차간격 없음"
	case e1 != nil || e2 != nil:
		rep.Skipped = "첫차/막차 시각 파싱 실패"
	case first == last:
		// API 는 첫차·막차를 모르면 둘 다 자정(…000000)으로 준다(실측 82노선, 전부 00:00:00). 24시간 운행이 아니다.
		rep.Skipped = "첫차·막차 시각 없음"
	}
	if rep.Skipped != "" {
		return busResult{routes, rep}
	}
	if last < first { // 막차가 자정 넘김
		last += 24 * 3600
	}
	routeID := "B_" + r.ID
	c := busColor(r.Type)
	routes = append(routes, []string{routeID, BusAgencyID, r.Name, r.StartName + " ~ " + r.EndName, "3", c, textColor(c)})

	// 누적 소요(초)는 전 구간으로 계산한다. bbox 밖 정류장을 기록에서 빼도 그 구간의 주행시간은 이어져야 한다.
	times := make([]int, len(b.Stops))
	for i, s := range b.Stops {
		if i == 0 {
			continue
		}
		distance, _ := strconv.Atoi(strings.TrimSpace(s.SectDist))
		kmh, slow, capped := busSectionKMH(s.SectSpd, r.Type)
		if slow {
			rep.SlowSections++
		}
		if capped {
			rep.CappedSections++
		}
		times[i] = times[i-1] + int(float64(distance)/(kmh*1000/3600)+0.5) + dwellSeconds(r.Type)
	}
	rep.TravelSeconds = times[len(times)-1]

	// 회차 지점(transYn=Y)에서 상행(기점→회차)·하행(회차→종점) 두 trip 으로 나눈다.
	// 회차가 없거나 양 끝이면 한 방향(접미사 없음).
	k := -1
	for i, s := range b.Stops {
		if strings.TrimSpace(s.TransYn) == "Y" {
			k = i
			break
		}
	}
	type direction struct {
		from, to   int
		suffix, id string
		headsign   string
	}
	pathPts := busPathPoints(b.Path)
	var pathCum []float64
	var matches []busStopMatch
	if len(pathPts) >= 2 {
		pathCum = geo.Cumulative(pathPts)
		matches = matchBusStops(pathPts, pathCum, b.Stops)
	}
	dirs := []direction{{0, len(b.Stops) - 1, "", "0", r.EndName}}
	if k > 0 && k < len(b.Stops)-1 {
		dirs = []direction{{0, k, "0", "0", b.Stops[k].Name}, {k, len(b.Stops) - 1, "1", "1", r.EndName}}
	}
	for _, d := range dirs {
		var inside []int // 서울 bbox 안의 정류장만 기록한다
		for i := d.from; i <= d.to; i++ {
			if insideBBox(b.Stops[i]) {
				inside = append(inside, i)
			}
		}
		if len(inside) < 2 {
			rep.DroppedDirections++
			continue
		}
		// 기점 출발 후 이 방향의 첫 기록 정류장까지 걸리는 시간. bbox 클리핑으로 앞이 잘리면 회차지가 아니라
		// 첫 안쪽 정류장이 기준이다 — OTP 는 배차 trip 의 첫 stop_time 을 0 으로 정규화하므로(실측 441번: 누적
		// 53분 18초가 사라져 04:20 출발) frequencies 시작도 그만큼 늦춰야 실제 통과 시각과 맞는다.
		off := times[inside[0]]
		rel := make([]int, len(inside))
		begin, lastTm := make([]int, len(inside)), make([]int, len(inside))
		beginOK, lastOK := make([]bool, len(inside)), make([]bool, len(inside))
		for n, i := range inside {
			rel[n] = times[i] - off
			begin[n], beginOK[n] = busStopClock(b.Stops[i].BeginTm, first)
			lastTm[n], lastOK[n] = busStopClock(b.Stops[i].LastTm, first)
		}
		start, end := busWindow(first, last, off, rel, begin, lastTm, beginOK, lastOK)
		// 운행 시간대가 남지 않으면 그 방향은 trip·shape·정류장 없이 뺀다.
		if start >= end {
			rep.NoServiceDirections++
			continue
		}
		if start > first+off || end < last+off {
			rep.NarrowedDirections++
		}
		tripID := routeID + "_T" + d.suffix
		shapeID := ""
		shapePts, shapeDists, hasShape := busShape(pathPts, pathCum, matches, b.Stops, inside)
		if hasShape {
			shapeID = "BSH_" + r.ID + "_" + d.id
			*shapes = append(*shapes, shapeRows(shapeID, shapePts)...)
			rep.Shapes++
		} else {
			rep.NoShapeDirections++
		}
		*trips = append(*trips, []string{routeID, "ALL", tripID, d.headsign, d.id, shapeID})
		*freqs = append(*freqs, []string{tripID, fmtTime(start), fmtTime(end), strconv.Itoa(term * 60), "1"})
		for n, i := range inside {
			s := b.Stops[i]
			distance := ""
			if hasShape {
				distance = fmtDist(shapeDists[n])
			}
			stopID := "BS_" + strings.TrimSpace(s.StationID)
			if _, ok := stops[stopID]; !ok {
				stops[stopID] = []string{stopID, s.Name, strings.TrimSpace(s.Lat), strings.TrimSpace(s.Lon)}
			}
			seq := strconv.Itoa(i + 1)
			pd := "" // pickup_type·drop_off_type: 비우면 0(승하차 가능)
			if busNoBoarding(s.Name) {
				pd = "1"
				rep.NoBoardingStops++
			}
			*stopTimes = append(*stopTimes,
				[]string{tripID, fmtTime(rel[n]), fmtTime(rel[n]), stopID, seq, distance, pd, pd})
		}
	}
	// 전 방향이 빠지면 노선 자체를 제외
	switch {
	case rep.DroppedDirections == len(dirs):
		rep.Skipped = "서울 bbox 안 정류장 2개 미만"
	case rep.DroppedDirections+rep.NoServiceDirections == len(dirs):
		rep.Skipped = "정류장별 첫차·막차로 좁힌 운행 시간대 없음"
	}
	return busResult{routes, rep}
}

// 서울 OSM 추출 bbox(otp/extract_seoul.py, backend route.MinLon 등과 같은 값). 밖의 정류장은 도로망이 없어
// OTP 빌드에서 IsolatedStop 이 되므로 stop_times 에 넣지 않는다(정류장 18.8%·504노선 실측 2026-09-13).
const (
	BBoxMinLon, BBoxMinLat, BBoxMaxLon, BBoxMaxLat = 126.70, 37.38, 127.25, 37.75
)

func insideBBox(s seoulbus.Stop) bool {
	lon, e1 := strconv.ParseFloat(strings.TrimSpace(s.Lon), 64)
	lat, e2 := strconv.ParseFloat(strings.TrimSpace(s.Lat), 64)
	if e1 != nil || e2 != nil {
		return false
	}
	return lon >= BBoxMinLon && lon <= BBoxMaxLon && lat >= BBoxMinLat && lat <= BBoxMaxLat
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

// hhmmss 는 "20260912041000" 에서 04:10:00 을 초로 돌려준다.
func hhmmss(s string) (int, error) {
	s = strings.TrimSpace(s)
	if len(s) != 14 {
		return 0, fmt.Errorf("시각 형식 아님: %q", s)
	}
	h, e1 := strconv.Atoi(s[8:10])
	m, e2 := strconv.Atoi(s[10:12])
	seconds, e3 := strconv.Atoi(s[12:14])
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, fmt.Errorf("시각 형식 아님: %q", s)
	}
	return h*3600 + m*60 + seconds, nil
}

func fmtTime(seconds int) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds%3600/60, seconds%60)
}

type writer struct {
	zw  *zip.Writer
	err error
}

func (w *writer) table(name string, header []string, rows [][]string) {
	if w.err != nil {
		return
	}
	var f io.Writer
	f, w.err = w.zw.Create(name)
	if w.err != nil {
		return
	}
	cw := csv.NewWriter(f)
	cw.UseCRLF = false
	if w.err = cw.Write(header); w.err != nil {
		return
	}
	if w.err = cw.WriteAll(rows); w.err != nil {
		return
	}
	w.err = cw.Error()
}
