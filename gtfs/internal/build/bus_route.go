package build

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/geo"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// 버스 속도 폴백과 정차시간은 위치 표본으로 정한 초기값이며 시간대별 표본으로 재보정한다.
// MinSectionSpeedKilometersPerHour: 구간속도(sectSpd)가 이 값 미만이면 결측으로 보고 FallbackSpeedKilometersPerHour 를
// 쓴다. 출처: fetch 캐시의 구간속도와 정류장별 첫차 시각 대조. 캐시를 새로 받으면 다시 잰다.
const (
	FallbackSpeedKilometersPerHour   = 18.0
	MinSectionSpeedKilometersPerHour = 5.0
	DwellTrunkSeconds                = 38 // routeType 3 간선
	DwellBranchSeconds               = 30 // routeType 4 지선. 미측정 유형(순환·인천·경기·심야 등)도 정류장 간격이 비슷해 이 값을 쓴다
)

func addBuses(feed *feed, buses []BusRoute, report *Report) {
	stops := map[string][]string{}
	for _, bus := range buses {
		result := addBusRoute(bus, feed.routes, &feed.trips, &feed.stopTimes, &feed.frequencies, &feed.shapes, stops)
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

type busResult struct {
	routes [][]string
	report RouteReport
}

// addBusRoute 는 노선 하나를 routes/trips/stop_times/frequencies 행으로 바꾼다.
// 회차 지점이 있으면 상행(`_T0`)·하행(`_T1`)으로 나누고, 없으면 접미사 없이 한 방향이다.
// 방향마다 trip 은 `_T` 하나다: 방향 첫 정류장 00:00:00 기준 상대시각 + frequencies(첫차~막차를 정류장별 실제
// 첫차·막차에 맞춰 좁힌 시간대(busWindow), exact_times=1). 시간대가 남지 않는 방향은 trip·shape·정류장 없이 뺀다.
// exact_times=0 이면 OTP 2.10 이 승차마다 배차간격 전체를 대기로 더한다(출발 위상과 무관, 실측).
// exact_times=1 은 첫차부터 배차간격 격자로 출발하는 고정 시간표로 다뤄 대기가 위상에 따라 0~배차간격이 된다.
// GTFS 의 frequencies end_time 은 배타적이고 OTP 2.10 도 `< end` 로 비교하므로 막차 시각 자체의 출발은 생성되지 않는다.
// 막차는 frequencies 의 end_time 으로만 표현한다. 막차 1회를 절대시각 stop_times 로 따로 두는 trip 은 OTP 2.10 이
// frequencies 가 있는 패턴에서 경로 탐색에 쓰지 않아(실측) 만들지 않는다.
// 가상·미정차 지점(busNoBoarding)은 승하차 불가(pickup_type·drop_off_type 1).
func addBusRoute(bus BusRoute, routes [][]string, trips, stopTimes, frequencies, shapes *[][]string,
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
	line.times = calculateBusTravelTimes(bus, &report)
	report.TravelSeconds = line.times[len(line.times)-1]
	line.pathPoints = busPathPoints(bus.Path)
	if len(line.pathPoints) >= 2 {
		line.pathCumulativeMeters = geo.CumulativeMeters(line.pathPoints)
		line.matches = matchBusStops(line.pathPoints, line.pathCumulativeMeters, bus.Stops)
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

// busLine 은 addBusRoute 가 노선 하나를 행으로 바꾸는 동안 방향끼리 같이 쓰는 값.
type busLine struct {
	bus                  BusRoute
	routeID              string
	term                 int   // 배차간격(분)
	first, last          int   // 기점 첫차·막차(초). 막차가 자정을 넘기면 24시간을 더한 값
	times                []int // 기점부터 정류장까지 누적 소요(초)
	pathPoints           []geo.Point
	pathCumulativeMeters []float64
	matches              []busStopMatch
	report               *RouteReport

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

// calculateBusTravelTimes 는 기점부터 정류장까지 누적 소요(초). 전 구간으로 계산한다 — bbox 밖 정류장을 기록에서 빼도 그 구간의
// 주행시간은 이어져야 한다.
func calculateBusTravelTimes(bus BusRoute, report *RouteReport) []int {
	times := make([]int, len(bus.Stops))
	for i, stop := range bus.Stops {
		if i == 0 {
			continue
		}
		distance, _ := strconv.Atoi(strings.TrimSpace(stop.SectionDistance))
		kilometersPerHour, slow, capped := busSectionSpeedKilometersPerHour(stop.SectionSpeed, bus.Route.Type)
		if slow {
			report.SlowSections++
		}
		if capped {
			report.CappedSections++
		}
		times[i] = times[i-1] + int(float64(distance)/(kilometersPerHour*1000/3600)+0.5) + dwellSeconds(bus.Route.Type)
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
		if insideBoundingBox(l.bus.Stops[i]) {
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
	shapePoints, shapeDistancesMeters, hasShape := busShape(l.pathPoints, l.pathCumulativeMeters, l.matches, l.bus.Stops,
		inside)
	if hasShape {
		shapeID = "BSH_" + l.bus.Route.ID + "_" + direction.id
		*l.shapes = append(*l.shapes, shapeRows(shapeID, shapePoints)...)
		l.report.Shapes++
	} else {
		l.report.NoShapeDirections++
		shapeDistancesMeters = nil
	}
	*l.trips = append(*l.trips, []string{l.routeID, "ALL", tripID, direction.headsign, direction.id, shapeID})
	*l.frequencies = append(*l.frequencies,
		[]string{tripID, formatTime(start), formatTime(end), strconv.Itoa(l.term * 60), "1"})
	l.addStopTimes(tripID, inside, relative, shapeDistancesMeters)
}

// serviceWindow 는 방향의 기록 정류장(inside)별 상대시각 relative, 기점에서 첫 기록 정류장까지의 소요 offset, frequencies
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

// addStopTimes 는 방향 하나의 정차 행과 처음 보는 정류장 행을 덧붙인다. shapeDistancesMeters 가 nil 이면 shape 가 없는
// 방향이다.
func (l *busLine) addStopTimes(tripID string, inside, relative []int, shapeDistancesMeters []float64) {
	for position, i := range inside {
		stop := l.bus.Stops[i]
		distance := ""
		if shapeDistancesMeters != nil {
			distance = formatDistance(shapeDistancesMeters[position])
		}
		stopID := "BS_" + strings.TrimSpace(stop.StationID)
		if _, ok := l.stops[stopID]; !ok {
			l.stops[stopID] = []string{stopID, stop.Name, strings.TrimSpace(stop.Latitude), strings.TrimSpace(stop.Longitude)}
		}
		sequence := strconv.Itoa(i + 1)
		pickupDropOff := "" // pickup_type·drop_off_type: 비우면 0(승하차 가능)
		if busNoBoarding(stop.Name) {
			pickupDropOff = "1"
			l.report.NoBoardingStops++
		}
		*l.stopTimes = append(*l.stopTimes, []string{tripID, formatTime(relative[position]),
			formatTime(relative[position]), stopID, sequence, distance, pickupDropOff, pickupDropOff})
	}
}

// 서울 OSM 추출 bbox(otp/extract_seoul.py, backend route.MinLongitude 등과 같은 값). 밖의 정류장은 도로망이 없어
// OTP 빌드에서 IsolatedStop 이 되므로 stop_times 에 넣지 않는다(실측).
const (
	BoundingBoxMinLongitude, BoundingBoxMinLatitude = 126.70, 37.38
	BoundingBoxMaxLongitude, BoundingBoxMaxLatitude = 127.25, 37.75
)

func insideBoundingBox(stop seoulbus.Stop) bool {
	longitude, err1 := strconv.ParseFloat(strings.TrimSpace(stop.Longitude), 64)
	latitude, err2 := strconv.ParseFloat(strings.TrimSpace(stop.Latitude), 64)
	if err1 != nil || err2 != nil {
		return false
	}
	return longitude >= BoundingBoxMinLongitude && longitude <= BoundingBoxMaxLongitude &&
		latitude >= BoundingBoxMinLatitude && latitude <= BoundingBoxMaxLatitude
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
