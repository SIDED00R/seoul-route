package build

import (
	"fmt"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// 서울교통공사 열차운행시각표(seoulmetro)로 1~9호선 trip 을 만드는 규칙. 수치 근거는 docs/gtfs-generator.md.
//   - 시각표 파일(공공데이터포털 15098251, 요일별 DAY/SAT/END)로 1~9호선 trip 을 전부 대체한다.
//   - 파일럿 trip 중 route_id 가 RR_ACC1_S-1-01-… ~ 09-… 인 것은 버린다(나머지 노선은 파일럿 그대로, service ALL).
//     역·부모역·transfers 는 파일럿 것을 계속 쓴다.
//   - route: 호선당 하나(M_<호선>), 급행은 M_<호선>_X. service: DAY→WEEKDAY(월~금), SAT→SAT, END→SUN(일). 공휴일은
//     calendar_dates 로 SUN 을 쓴다(holidays.go). direction_id: UP·IN 0, DOWN·OUT 1. headsign 은 도착역.
//   - 시각표 역 코드가 파일럿 stops 에 없으면 "<역사명>(<호선>호선)" 이름으로 찾고, 그래도 없으면 그 정차만 뺀다
//     (SkippedStops). 남는 정차가 2개 미만이면 trip 을 뺀다.
//   - 시각이 역행하는 열차(도착이 앞 정차 출발보다 이르거나 출발이 도착보다 이른 정차가 있는 열차)는 통째로 뺀다
//     (NonMonotonic).
const (
	MetroAgencyID    = "A_SEOULMETRO"
	metroPilotPrefix = "RR_ACC1_S-1-0" // 파일럿 1~9호선 route_id 접두("RR_ACC1_S-1-01-1D" …)
)

type metroStatistics struct {
	Trips        int
	SkippedStops int // 파일럿에 없는 역 코드·이름이라 뺀 정차
	SkippedTrips int // 정차 2개 미만이라 뺀 열차
	NameMatched  int // 역 코드 대신 이름으로 찾은 정차
	NonMonotonic int // 시각이 역행해 뺀 열차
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
	metroRoutes, metroTrains, metroStopTimes, metroStatistics := metroRows(sources.metro, stopIDs, stopByName)
	made := tripRoutes(metroTrains)
	for _, row := range sources.subway.Routes {
		if !metroReplacesRoute(row["route_id"]) {
			continue
		}
		line := row["route_id"][len(metroPilotPrefix) : len(metroPilotPrefix)+1]
		if !made["M_"+line] && !made["M_"+line+"_X"] {
			return fmt.Errorf("서울교통공사 시각표에 %s호선 열차가 없다(파일럿 trip 을 대체할 수 없음)", line)
		}
	}
	feed.routes = append(feed.routes, metroRoutes...)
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

// metroReplacesRoute 는 파일럿 route_id 가 시각표로 대체되는 1~9호선인지.
func metroReplacesRoute(routeID string) bool {
	if !strings.HasPrefix(routeID, metroPilotPrefix) {
		return false
	}
	rest := routeID[len(metroPilotPrefix):]
	return len(rest) >= 2 && rest[0] >= '1' && rest[0] <= '9' && rest[1] == '-'
}

// metroRows 는 routes·trips·stop_times 행을 만든다. stopIDs 는 파일럿 stop_id 집합, stopByName 은 파일럿 stop_name → stop_id.
// 열차는 입력 순(호선·요일·코드)이라 결정적이다.
func metroRows(timetable *seoulmetro.Timetable, stopIDs map[string]bool, stopByName map[string]string) (
	routes, trips, stopTimes [][]string, statistics metroStatistics) {
	seenRoute := map[string]bool{}
	for _, train := range timetable.Trains {
		routeID := "M_" + train.Line
		name := train.Line + "호선"
		if train.Express {
			routeID += "_X"
			name += "(급행)"
		}
		rows, monotonic := makeMetroStopRows(train, stopIDs, stopByName, &statistics)
		if !monotonic {
			statistics.NonMonotonic++
			continue
		}
		if len(rows) < 2 {
			statistics.SkippedTrips++
			continue
		}
		if !seenRoute[routeID] {
			seenRoute[routeID] = true
			color := metroColor(train.Line)
			routes = append(routes, []string{routeID, MetroAgencyID, train.Line + "호선", name, "1", color, textColor(color)})
		}
		tripID := "M_" + train.Line + "_" + train.Day + "_" + train.Code
		directionID := "0"
		if train.Direction == "DOWN" || train.Direction == "OUT" {
			directionID = "1"
		}
		trips = append(trips, []string{routeID, metroService(train.Day), tripID, train.Destination, directionID})
		for i, row := range rows {
			row[0] = tripID
			row[4] = formatInt(i + 1)
			stopTimes = append(stopTimes, row)
		}
		statistics.Trips++
	}
	return routes, trips, stopTimes, statistics
}

// makeMetroStopRows 는 열차 train 의 정차를 stop_times 행(trip_id 와 순번은 빈 칸)으로 바꾼다. 역 코드로 못 찾은 역은 이름으로
// 찾고(statistics.NameMatched), 그래도 없으면 뺀다(statistics.SkippedStops). 시각이 역행하면 monotonic 이 false 다.
func makeMetroStopRows(train seoulmetro.Train, stopIDs map[string]bool, stopByName map[string]string,
	statistics *metroStatistics) (rows [][]string, monotonic bool) {
	previousDeparture := ""
	for _, stopTime := range train.Stops {
		id := "RS_ACC1_S-1-" + stopTime.Code
		if !stopIDs[id] {
			byName, ok := stopByName[stopTime.Name+"("+train.Line+"호선)"]
			if !ok {
				statistics.SkippedStops++
				continue
			}
			id = byName
			statistics.NameMatched++
		}
		arrival, departure := stopTime.Arrival, stopTime.Departure
		if arrival == "" {
			arrival = departure
		}
		if departure == "" {
			departure = arrival
		}
		if arrival < previousDeparture || departure < arrival {
			return rows, false
		}
		previousDeparture = departure
		rows = append(rows, []string{"", arrival, departure, id, ""})
	}
	return rows, true
}

func metroService(day string) string {
	switch day {
	case "SAT":
		return "SAT"
	case "END":
		return "SUN"
	default:
		return "WEEKDAY"
	}
}

// metroCalendar 는 시각표용 service 행(월~금 / 토 / 일).
func metroCalendar() [][]string {
	return [][]string{
		{"WEEKDAY", "1", "1", "1", "1", "1", "0", "0", ServiceStart, ServiceEnd},
		{"SAT", "0", "0", "0", "0", "0", "1", "0", ServiceStart, ServiceEnd},
		{"SUN", "0", "0", "0", "0", "0", "0", "1", ServiceStart, ServiceEnd},
	}
}
