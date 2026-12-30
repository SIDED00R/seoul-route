// Package ktdb 는 국가교통DB GTFS 파일럿(2025-03 평일 1일)에서 도시철도만 읽는다.
// 파일럿 route_type 은 비표준(1 = 도시철도/경전철)이고 stop_id 는 RS_, route_id 는 RR_ 접두사라 버스 ID 와 겹치지 않는다.
package ktdb

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const utf8BOM = "\xef\xbb\xbf"

type Row = map[string]string

// Subway 는 bbox 를 지나는 도시철도 trip 과 그 참조 행이다.
type Subway struct {
	Routes    []Row
	Trips     []Row
	StopTimes []Row
	Stops     []Row
	Transfers []Row
	// CoordinateFixMissed: stopCoordinateFixes 중 stop 이 없거나 원본 좌표가 from 과 달라 적용하지 않은 stop_id.
	CoordinateFixMissed []string
	// WalkedTransferMissed: walked_transfers.csv 의 짝 중 transfers 행이 없어 넣지 않은 짝(stop_id 두 개).
	WalkedTransferMissed []string
}

type BoundingBox struct{ MinLongitude, MinLatitude, MaxLongitude, MaxLatitude float64 }

func (b BoundingBox) Contains(longitude, latitude float64) bool {
	return longitude >= b.MinLongitude && longitude <= b.MaxLongitude && latitude >= b.MinLatitude &&
		latitude <= b.MaxLatitude
}

// Load 는 directory 의 파일럿 txt 를 읽어 route_type=="1"(도시철도) 이면서
// bbox 안 정류장을 하나라도 지나는 trip 만 남긴다.
func Load(directory string, boundingBox BoundingBox) (*Subway, error) {
	subway := &Subway{}
	keepRoutes, err := subway.readRoutes(directory)
	if err != nil {
		return nil, err
	}
	stopByID, inBox, err := subway.readStops(directory, boundingBox)
	if err != nil {
		return nil, err
	}
	trips, err := subway.read(directory, "trips.txt")
	if err != nil {
		return nil, err
	}
	railTrips := map[string]bool{}
	for _, trip := range trips {
		if keepRoutes[trip["route_id"]] {
			railTrips[trip["trip_id"]] = true
		}
	}
	usedStops, err := subway.readTripsInBox(directory, trips, railTrips, inBox)
	if err != nil {
		return nil, err
	}
	subway.keepUsed(stopByID, usedStops)
	transfers, err := subway.read(directory, "transfers.txt")
	if err != nil {
		return nil, err
	}
	subway.Transfers = filter(transfers,
		func(row Row) bool { return usedStops[row["from_stop_id"]] && usedStops[row["to_stop_id"]] })
	subway.WalkedTransferMissed = applyWalkedTransfers(subway.Transfers, walkedTransfers)
	if len(subway.Trips) == 0 {
		return nil, fmt.Errorf("ktdb: bbox 안 도시철도 trip 이 없다 (%s)", directory)
	}
	return subway, nil
}

// keepUsed 는 남긴 trip 이 쓰는 노선만 s.Routes 에 남기고, 그 trip 이 서는 정류장을 stop_id 순으로 s.Stops 에 담는다.
func (s *Subway) keepUsed(stopByID map[string]Row, usedStops map[string]bool) {
	usedRoutes := map[string]bool{}
	for _, trip := range s.Trips {
		usedRoutes[trip["route_id"]] = true
	}
	s.Routes = filter(s.Routes, func(row Row) bool { return usedRoutes[row["route_id"]] })
	for id := range usedStops {
		if row, ok := stopByID[id]; ok {
			s.Stops = append(s.Stops, row)
		}
	}
	// 맵 순회 순서는 실행마다 다르다. 정렬하지 않으면 생성 GTFS 의 stops.txt 행 순서가 빌드마다 바뀐다.
	sort.Slice(s.Stops, func(i, j int) bool { return s.Stops[i]["stop_id"] < s.Stops[j]["stop_id"] })
}

// readRoutes 는 도시철도(route_type 1) 노선을 s.Routes 에 담고 그 route_id 집합을 돌려준다.
func (s *Subway) readRoutes(directory string) (map[string]bool, error) {
	routes, err := s.read(directory, "routes.txt")
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, row := range routes {
		if row["route_type"] == "1" {
			keep[row["route_id"]] = true
			s.Routes = append(s.Routes, row)
		}
	}
	return keep, nil
}

// readStops 는 좌표를 보정한 정류장을 stop_id 로 찾는 표와, bbox 안에 있는 stop_id 집합을 돌려준다.
func (s *Subway) readStops(directory string, boundingBox BoundingBox) (stopByID map[string]Row, inBox map[string]bool,
	err error) {
	stops, err := s.read(directory, "stops.txt")
	if err != nil {
		return nil, nil, err
	}
	s.CoordinateFixMissed = fixStopCoordinates(stops, stopCoordinateFixes)
	stopByID = map[string]Row{}
	inBox = map[string]bool{}
	for _, row := range stops {
		stopByID[row["stop_id"]] = row
		longitude, err1 := strconv.ParseFloat(row["stop_lon"], 64)
		latitude, err2 := strconv.ParseFloat(row["stop_lat"], 64)
		if err1 == nil && err2 == nil && boundingBox.Contains(longitude, latitude) {
			inBox[row["stop_id"]] = true
		}
	}
	return stopByID, inBox, nil
}

// readTripsInBox 는 railTrips 가운데 inBox 정류장을 하나라도 지나는 trip 과 그 정차를 s.Trips·s.StopTimes 에 담고,
// 그 trip 들이 서는 stop_id 집합을 돌려준다.
func (s *Subway) readTripsInBox(
	directory string,
	trips []Row,
	railTrips, inBox map[string]bool,
) (map[string]bool, error) {
	// stop_times 는 1.4GB 라 두 번 스트리밍한다: 1) bbox 를 지나는 trip 확정 2) 그 trip 의 행 수집.
	keepTrips := map[string]bool{}
	err := s.stream(directory, "stop_times.txt", func(row Row) {
		if railTrips[row["trip_id"]] && inBox[row["stop_id"]] {
			keepTrips[row["trip_id"]] = true
		}
	})
	if err != nil {
		return nil, err
	}
	usedStops := map[string]bool{}
	err = s.stream(directory, "stop_times.txt", func(row Row) {
		if keepTrips[row["trip_id"]] {
			s.StopTimes = append(s.StopTimes, row)
			usedStops[row["stop_id"]] = true
		}
	})
	if err != nil {
		return nil, err
	}
	for _, trip := range trips {
		if keepTrips[trip["trip_id"]] {
			s.Trips = append(s.Trips, trip)
		}
	}
	return usedStops, nil
}

func (s *Subway) read(directory, name string) ([]Row, error) {
	var rows []Row
	err := s.stream(directory, name, func(row Row) { rows = append(rows, row) })
	return rows, err
}

func (s *Subway) stream(directory, name string, visit func(Row)) error {
	file, err := os.Open(filepath.Join(directory, name))
	if err != nil {
		return err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.ReuseRecord = true
	first, err := reader.Read()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	// ReuseRecord 라 Read 가 돌려준 슬라이스는 다음 Read 에서 덮인다 → 헤더는 복사본을 쓴다.
	header := append([]string(nil), first...)
	header[0] = strings.TrimPrefix(header[0], utf8BOM) // 파일럿 일부 파일은 UTF-8 BOM 으로 시작한다
	for {
		record, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		row := make(Row, len(header))
		for i, column := range header {
			if i < len(record) {
				row[column] = record[i]
			}
		}
		visit(row)
	}
}

func filter(rows []Row, keep func(Row) bool) []Row {
	out := rows[:0:0]
	for _, row := range rows {
		if keep(row) {
			out = append(out, row)
		}
	}
	return out
}
