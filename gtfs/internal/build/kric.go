package build

import (
	"fmt"
	"sort"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
)

// kricNearestMeters: 이름이 같은 파일럿 역이 없을 때 레일포털 역을 좌표로 붙이는 최대 거리.
const kricNearestMeters = 300.0

type kricStatistics struct {
	Trips          int
	SkippedStops   int
	SkippedTrips   int
	NearestMatched int
	NonMonotonic   int
}

// pilotStop 은 파일럿 stop 한 개(이름·좌표). kricRows 가 노선별 후보로 쓴다.
type pilotStop struct {
	ID                  string
	Name                string
	Latitude, Longitude float64
}

// addKRICTimetable 은 레일포털(KRIC) 시각표 trip 으로 코레일·민자 노선의 파일럿 trip 을 대체한다. 대상은 kric-stations.csv 에
// 있는 노선(otp/fetch_kric_timetable.py 산출)이고, 역·부모역·통로는 파일럿 것을 계속 쓴다. 열차가 하나도 없는 노선이
// 있으면 오류다.
func addKRICTimetable(feed *feed, sources sources, pilotNames map[string]string, pilotStops map[string][]pilotStop,
	report *Report) error {
	kricRoutes, kricTrains, kricStopTimes, statistics := kricRows(sources.kricTimetable, pilotStops, pilotNames)
	made := tripRoutes(kricTrains)
	for _, code := range sortedLineCodes(sources.kricTimetable) {
		if !made["K_"+code] {
			return fmt.Errorf("레일포털 시각표에 노선 %s 의 열차가 없다(파일럿 trip 을 대체할 수 없음)", code)
		}
	}
	feed.routes = append(feed.routes, kricRoutes...)
	feed.trips = append(feed.trips, kricTrains...)
	feed.stopTimes = append(feed.stopTimes, kricStopTimes...)
	report.KRICLineCount = len(sources.kricTimetable.Lines)
	report.KRICTripCount = statistics.Trips
	report.KRICSkippedStopCount, report.KRICSkippedTripCount = statistics.SkippedStops, statistics.SkippedTrips
	report.KRICNearestMatchedCount, report.KRICNonMonotonicCount = statistics.NearestMatched, statistics.NonMonotonic
	report.KRICDuplicateRowCount = sources.kricTimetable.DuplicateCount
	report.KRICPassingCount = sources.kricTimetable.PassingCount
	return nil
}

// linePilotStops 는 노선 코드 → 정차역 집합 lineStopIDs 를 노선 코드 → 이름·좌표가 있는 파일럿 stop 목록으로 바꾼다.
func linePilotStops(stops []ktdb.Row, lineStopIDs map[string]map[string]bool) map[string][]pilotStop {
	stopRow := map[string]ktdb.Row{}
	for _, stop := range stops {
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
	return pilotStops
}

// kricLineOf 는 파일럿 route_id "RR_ACC1_S-1-KJ-1D" 에서 노선 코드 "KJ" 를 꺼낸다. 형식이 다르면 "".
func kricLineOf(routeID string) string {
	parts := strings.Split(routeID, "-")
	if len(parts) < 4 || parts[0] != "RR_ACC1_S" {
		return ""
	}
	return parts[2]
}

// kricAgencies 는 시각표에 있는 운영기관마다 agency 행을 만든다(코드 순).
func kricAgencies(timetable *kric.Timetable) [][]string {
	names := map[string]string{"KR": "코레일", "AR": "공항철도", "DX": "신분당선(네오트랜스)", "UL": "의정부경전철",
		"SL": "신림선(남서울경전철)", "UI": "우이신설경전철", "GM": "김포골드라인", "IC": "인천교통공사"}
	seen := map[string]bool{}
	var rows [][]string
	for _, code := range sortedLineCodes(timetable) {
		operator := timetable.Lines[code].Operator
		if seen[operator] {
			continue
		}
		seen[operator] = true
		name := names[operator]
		if name == "" {
			name = operator
		}
		rows = append(rows, []string{"A_" + operator, name, "https://data.kric.go.kr/", "Asia/Seoul"})
	}
	return rows
}

func sortedLineCodes(timetable *kric.Timetable) []string {
	codes := make([]string, 0, len(timetable.Lines))
	for code := range timetable.Lines {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes
}

// kricNeedsSaturdaySunday: 토요일 시각표가 없는 노선이 하나라도 있으면 SATSUN service 가 필요하다.
func kricNeedsSaturdaySunday(timetable *kric.Timetable) bool {
	for _, line := range timetable.Lines {
		if !line.HasSaturday {
			return true
		}
	}
	return false
}

// kricRows 는 routes·trips·stop_times 행을 만든다. pilotStops 는 노선 코드 → 그 노선 파일럿 trip 이 서는 stop 들,
// pilotNames 는 노선 코드 → 파일럿 route_short_name(앱 표시용, 예 "경의중앙선").
func kricRows(timetable *kric.Timetable, pilotStops map[string][]pilotStop, pilotNames map[string]string) (
	routes, trips, stopTimes [][]string, statistics kricStatistics) {
	stopOf := map[string]map[string]string{}          // 노선 → 레일포털 역 코드 → 파일럿 stop_id
	stationOf := map[string]map[string]kric.Station{} // 노선 → 역 코드 → 역
	for _, code := range sortedLineCodes(timetable) {
		line := timetable.Lines[code]
		stopOf[code], stationOf[code] = map[string]string{}, map[string]kric.Station{}
		for _, station := range line.Stations {
			stationOf[code][station.Code] = station
			if id, nearest, ok := matchPilotStop(station, line, pilotStops[code]); ok {
				stopOf[code][station.Code] = id
				if nearest {
					statistics.NearestMatched++
				}
			}
		}
		routes = append(routes, kricRouteRow(code, line, pilotNames[code]))
	}
	routeRows, rows := makeKRICTripRows(timetable, stopOf, stationOf, &statistics)
	return routes, routeRows, rows, statistics
}

// kricRouteRow 는 노선 하나의 routes 행이다. 이름은 파일럿 이름 pilotName, 없으면 레일포털 노선 이름이다.
func kricRouteRow(code string, line *kric.Line, pilotName string) []string {
	name := pilotName
	if name == "" {
		name = line.Name
	}
	color := kricColor(code)
	return []string{"K_" + code, "A_" + line.Operator, name, name, "1", color, textColor(color)}
}

// makeKRICTripRows 는 열차마다 trips 행과 stop_times 행을 만든다. 시각이 역행하거나 정차가 2개 미만인 열차는 빼고 statistics 에 센다.
func makeKRICTripRows(timetable *kric.Timetable, stopOf map[string]map[string]string,
	stationOf map[string]map[string]kric.Station, statistics *kricStatistics) (trips, stopTimes [][]string) {
	for _, train := range timetable.Trains {
		rows, firstOrder, lastOrder, monotonic := makeKRICStopRows(train, stopOf[train.Line], stationOf[train.Line],
			statistics)
		if !monotonic {
			statistics.NonMonotonic++
			continue
		}
		if len(rows) < 2 {
			statistics.SkippedTrips++
			continue
		}
		service := kricService(train.Day, timetable.Lines[train.Line].HasSaturday)
		directionID := "0"
		if lastOrder < firstOrder {
			directionID = "1"
		}
		headsign := stationOf[train.Line][train.Terminal].Name
		if headsign == "" {
			headsign = stationOf[train.Line][train.Stops[len(train.Stops)-1].Code].Name
		}
		tripID := "K_" + train.Line + "_" + service + "_" + train.No
		trips = append(trips, []string{"K_" + train.Line, service, tripID, headsign, directionID})
		for i, row := range rows {
			row[0] = tripID
			row[4] = formatInt(i + 1)
			stopTimes = append(stopTimes, row)
		}
		statistics.Trips++
	}
	return trips, stopTimes
}

// makeKRICStopRows 는 열차 train 의 정차를 stop_times 행(trip_id 와 순번은 빈 칸)으로 바꾸고 첫·끝 정차역의 노선 내 순서를
// 돌려준다. stopOf 에 없는 역은 빼고 statistics.SkippedStops 에 센다. 시각이 역행하면 monotonic 이 false 다.
func makeKRICStopRows(train kric.Train, stopOf map[string]string, stationOf map[string]kric.Station,
	statistics *kricStatistics) (rows [][]string, firstOrder, lastOrder int, monotonic bool) {
	previousDeparture := ""
	for _, stopTime := range train.Stops {
		id, ok := stopOf[stopTime.Code]
		if !ok {
			statistics.SkippedStops++
			continue
		}
		arrival, departure := stopTime.Arrival, stopTime.Departure
		if arrival == "" {
			arrival = departure
		}
		if departure == "" {
			departure = arrival
		}
		if arrival < previousDeparture || departure < arrival {
			return rows, firstOrder, lastOrder, false
		}
		previousDeparture = departure
		if len(rows) == 0 {
			firstOrder = stationOf[stopTime.Code].Order
		}
		lastOrder = stationOf[stopTime.Code].Order
		rows = append(rows, []string{"", arrival, departure, id, ""})
	}
	return rows, firstOrder, lastOrder, true
}

// kricService 는 레일포털 운행 요일 코드(8 평일, 7 토, 9 휴일)의 service_id 다. 토요일 시각표가 없는 노선(코레일·공항철도·신분당
// 등, 실측)은 hasSaturday 가 false 이고 코드 9 를 토·일 공용(SATSUN)으로 쓴다.
func kricService(day string, hasSaturday bool) string {
	switch day {
	case "7":
		return "SAT"
	case "9":
		if !hasSaturday {
			return "SATSUN"
		}
		return "SUN"
	}
	return "WEEKDAY"
}

// matchPilotStop 은 레일포털 역을 파일럿 stop 에 붙인다. 레일포털 역 코드가 파일럿 stop_id 와 무관해 이름(괄호 앞)이 같은 것 중
// 최근접을 고르고, 없으면 kricNearestMeters 안 최근접을 고른다(nearest 가 true). 레일포털 좌표가 틀릴 수 있어, line 의 다른
// 역과 이름이 같은 stop 은 좌표로 고르지 않는다.
func matchPilotStop(station kric.Station, line *kric.Line, candidates []pilotStop) (id string, nearest, ok bool) {
	base := baseName(station.Name)
	bestMeters := -1.0
	for _, candidate := range candidates {
		if baseName(candidate.Name) != base {
			continue
		}
		meters := haversineMeters(station.Latitude, station.Longitude, candidate.Latitude, candidate.Longitude)
		if bestMeters < 0 || meters < bestMeters {
			bestMeters, id = meters, candidate.ID
		}
	}
	if id != "" {
		return id, false, true
	}
	if station.Latitude == 0 && station.Longitude == 0 {
		return "", false, false
	}
	bestMeters = kricNearestMeters
	for _, candidate := range candidates {
		meters := haversineMeters(station.Latitude, station.Longitude, candidate.Latitude, candidate.Longitude)
		if meters < bestMeters && !isOtherStation(station, line, candidate) {
			bestMeters, id = meters, candidate.ID
		}
	}
	return id, id != "", id != ""
}

// isOtherStation 은 candidate 가 line 에서 station 이 아닌 다른 역의 이름을 쓰는지다.
func isOtherStation(station kric.Station, line *kric.Line, candidate pilotStop) bool {
	for _, other := range line.Stations {
		if other.Code != station.Code && pilotStationName(other.Name) == baseName(candidate.Name) {
			return true
		}
	}
	return false
}
