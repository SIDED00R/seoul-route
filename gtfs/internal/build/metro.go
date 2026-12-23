package build

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

const (
	metroAgencyID    = "A_SEOULMETRO"
	metroPilotPrefix = "RR_ACC1_S-1-0" // 파일럿 1~9호선 route_id 접두("RR_ACC1_S-1-01-1D" …)
	metroStopPrefix  = "RS_ACC1_S-1-"  // 파일럿 stop_id 에서 서울교통공사 역 코드 앞부분
)

type metroStatistics struct {
	Trips           int
	SkippedStops    int             // 파일럿에 없는 역 코드·이름이라 뺀 정차
	SkippedStations map[string]bool // 그 정차의 역 "역이름(8호선)"
	SkippedTrips    int             // 정차 2개 미만이라 뺀 열차
	NameMatched     int             // 역 코드 대신 이름으로 찾은 정차
	NonMonotonic    int             // 시각이 역행해 뺀 열차
}

// addMetroTimetable 은 서울교통공사 열차운행시각표(공공데이터포털 15098251) trip 으로 1~9호선의 파일럿 trip 을 모두 대체한다.
// 역·부모역·transfers 는 파일럿 것을 계속 쓴다. 파일럿에 있는 호선의 열차가 시각표에 하나도 없으면 오류다.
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
	report.UnplacedStations = append(report.UnplacedStations, slices.Sorted(maps.Keys(metroStatistics.SkippedStations))...)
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
	statistics.SkippedStations = map[string]bool{}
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
			routes = append(routes, []string{routeID, metroAgencyID, train.Line + "호선", name, "1", color, textColor(color)})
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
		id := metroStopPrefix + stopTime.Code
		if !stopIDs[id] {
			platformName := stopTime.Name + "(" + train.Line + "호선)"
			byName, ok := stopByName[platformName]
			if !ok {
				statistics.SkippedStops++
				statistics.SkippedStations[platformName] = true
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

// metroService 는 시각표 요일(DAY·SAT·END)의 service_id 다. 공휴일은 calendar_dates 로 SUN 을 쓴다(holidays.go).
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
		{"WEEKDAY", "1", "1", "1", "1", "1", "0", "0", serviceStart, serviceEnd},
		{"SAT", "0", "0", "0", "0", "0", "1", "0", serviceStart, serviceEnd},
		{"SUN", "0", "0", "0", "0", "0", "0", "1", serviceStart, serviceEnd},
	}
}
