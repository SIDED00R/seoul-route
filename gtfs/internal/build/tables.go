package build

import (
	"archive/zip"
	"encoding/csv"
	"io"
)

// 열 위치: trips(route_id, service_id, trip_id, trip_headsign, direction_id, shape_id),
// stop_times(trip_id, arrival_time, departure_time, stop_id, stop_sequence, shape_dist_traveled).
const (
	tripRouteColumn, tripIDColumn, tripShapeColumn                 = 0, 2, 5
	stopTimeTripColumn, stopTimeStopColumn, stopTimeDistanceColumn = 0, 3, 5
)

// feed 는 zip 에 쓰기 전까지 모으는 표의 행.
type feed struct {
	routes, trips, stopTimes, frequencies, shapes, stopRows [][]string
	// trip_id → block_id(순환 열차 이어 타기, loop_blocks.go)
	blocks map[string]string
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

// padRows 는 열이 모자란 행을 빈 값으로 채운다(shape 열은 생산자마다 따로 넣지 않고 마지막에 맞춘다).
func padRows(rows [][]string, width int) {
	for i, row := range rows {
		for len(row) < width {
			row = append(row, "")
		}
		rows[i] = row
	}
}

// tripRoutes 는 trips 행([route_id, …])에 나온 route_id 집합.
func tripRoutes(trips [][]string) map[string]bool {
	out := map[string]bool{}
	for _, trip := range trips {
		out[trip[0]] = true
	}
	return out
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
