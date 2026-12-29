// Package build 는 서울 버스 API 응답, 경기도와 인천 버스 노선, 국가교통DB 도시철도를 합쳐 GTFS zip 을 만든다.
package build

import (
	"archive/zip"
	"fmt"
	"os"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

const (
	serviceStart   = "20260101"
	serviceEnd     = "20301231"
	busAgencyID    = "A_SEOULBUS"
	subwayAgencyID = "A1" // 파일럿 agency.txt 의 값 그대로
)

// BusRoute 는 fetch 결과 한 노선분이다.
type BusRoute struct {
	Route seoulbus.Route  `json:"route"`
	Stops []seoulbus.Stop `json:"stops"`
	// 노선 경로(getRoutePath). 이것과 AreaPath 둘 다 쓸 수 없는 방향은 shape 없이 정류장 사이를 직선으로 잇는다
	Path []seoulbus.PathPoint `json:"path"`
	// 경기도 자료에 있는 같은 노선의 경로. Path 를 쓸 수 없는 방향에 쓴다
	AreaPath []seoulbus.PathPoint `json:"-"`
}

// Build 는 out 에 GTFS zip 을 쓴다. 실패하면 out 을 건드리지 않는다. subway 가 nil 이면 버스만 쓰고, 아니면 subway.Stops 를
// 시각표의 역에 맞춰 고친다. metro·kricTimetable 이 nil 이면 그 노선은 파일럿 trip 을 쓰고, rail 이 nil 이면 도시철도 shape 이 없다.
// entrances 가 nil 이면 승강장 좌표에 출입구를 두고, stations 가 nil 이면 출입구 통로 거리를 승강장 좌표에서 잰다.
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

// writeFeed 는 표를 모두 writer 에 쓴다. 표를 쓰는 순서가 zip 안의 파일 순서다.
func writeFeed(writer *writer, buses []BusRoute, sources sources) (*Report, error) {
	report := &Report{}
	if err := writeAgencyAndCalendar(writer, sources); err != nil {
		return nil, err
	}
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

func writeAgencyAndCalendar(writer *writer, sources sources) error {
	agencies := [][]string{{busAgencyID, "서울시 버스", "https://bus.go.kr", "Asia/Seoul"}}
	if sources.subway != nil {
		agencies = append(agencies, []string{subwayAgencyID, "KTDB 도시철도 파일럿", "http://www.ktdb.go.kr/", "Asia/Seoul"})
	}
	if sources.useMetro {
		agencies = append(agencies, []string{metroAgencyID, "서울교통공사", "http://www.seoulmetro.co.kr/", "Asia/Seoul"})
	}
	if sources.useKRIC {
		agencies = append(agencies, kricAgencies(sources.kricTimetable)...)
	}
	writer.writeTable("agency.txt", []string{"agency_id", "agency_name", "agency_url", "agency_timezone"}, agencies)
	calendar := [][]string{{"ALL", "1", "1", "1", "1", "1", "1", "1", serviceStart, serviceEnd}}
	if sources.useMetro || sources.useKRIC {
		calendar = append(calendar, metroCalendar()...)
	}
	needsSaturdaySunday := sources.useKRIC && kricNeedsSaturdaySunday(sources.kricTimetable)
	if needsSaturdaySunday {
		calendar = append(calendar, []string{"SATSUN", "0", "0", "0", "0", "0", "1", "1", serviceStart, serviceEnd})
	}
	writer.writeTable("calendar.txt",
		[]string{"service_id", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday",
			"start_date", "end_date"}, calendar)
	if sources.useMetro || sources.useKRIC {
		holidayRows, err := holidayCalendarDates(needsSaturdaySunday)
		if err != nil {
			return err
		}
		writer.writeTable("calendar_dates.txt", []string{"service_id", "date", "exception_type"}, holidayRows)
	}
	return nil
}

func addSubway(writer *writer, feed *feed, sources sources, report *Report) error {
	pilotNames := addPilotRoutes(feed, sources)
	pilotStops := linePilotStops(sources.subway.Stops, addPilotTrips(feed, sources, report))
	if sources.useKRIC {
		addNewStations(sources.subway, sources.kricTimetable, pilotStops, report)
		if err := addKRICTimetable(feed, sources, pilotNames, pilotStops, report); err != nil {
			return err
		}
	}
	if sources.useMetro {
		if err := addMetroTimetable(feed, sources, report); err != nil {
			return err
		}
	}
	renameStations(sources.subway.Stops, timetableStationNames(sources, pilotStops), report)
	addStations(writer, feed, sources, report)
	report.SubwayTripCount = len(sources.subway.Trips)
	report.SubwayStopCount = len(sources.subway.Stops)
	return nil
}
