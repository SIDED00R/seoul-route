// Package surfacetrack 은 좌표들이 도시철도의 지상 선로 위에 있는지 본다. 앱이 지상 열차를 탔는지 판정할 때 쓴다.
// 자료는 otp/osm/extract_rail.py 가 OSM 으로 만든 rail-ways.csv 다.
package surfacetrack

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// nearMeters 는 선로 위로 볼 거리다. 지상 열차 안에서 잡힌 위치의 오차를 덮되 선로 옆 도로를 되도록 뺀다. 다시 정하는 방법은
// docs/guide-navigation.md "계획에 없는 지상 열차를 탔을 때" 에 있다.
const nearMeters = 20.0

// cellDegrees 는 격자 한 칸(약 111m×89m)이다. 선분을 stepMeters 마다 칸에 적으므로 이웃 칸까지 보면 nearMeters 안의 선분을
// 빠뜨리지 않는다.
const (
	cellDegrees = 0.001
	stepMeters  = 50.0
)

type cell struct{ latitude, longitude int }

type segment struct{ start, end geo.Point }

// Index 는 지상 선로의 선분을 격자로 담는다.
type Index struct{ segments map[cell][]segment }

// csvColumns 는 rail-ways.csv 에서 읽는 열이다. build 가 이 순서로 쓴다.
var csvColumns = [5]string{"ref", "way_id", "lat", "lon", "surface"}

// Load 는 rail-ways.csv(ref·way_id·seq 순 정렬)에서 surface 가 1 인 선로만 읽는다.
func Load(path string) (*Index, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	index, err := build(records)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return index, nil
}

func build(records [][]string) (*Index, error) {
	if len(records) == 0 {
		return nil, errors.New("헤더 없음")
	}
	columns, err := findColumns(records[0])
	if err != nil {
		return nil, err
	}
	index := &Index{segments: map[cell][]segment{}}
	var previous geo.Point
	previousWay := ""
	for _, record := range records[1:] {
		if record[columns[4]] != "1" {
			continue
		}
		latitude, errLatitude := strconv.ParseFloat(record[columns[2]], 64)
		longitude, errLongitude := strconv.ParseFloat(record[columns[3]], 64)
		if errLatitude != nil || errLongitude != nil {
			return nil, fmt.Errorf("좌표를 읽지 못함: %v", record)
		}
		point, way := geo.Point{Latitude: latitude, Longitude: longitude}, record[columns[0]]+"/"+record[columns[1]]
		if way == previousWay {
			index.add(segment{previous, point})
		}
		previous, previousWay = point, way
	}
	return index, nil
}

func findColumns(header []string) (columns [5]int, err error) {
	numberByName := map[string]int{}
	for i, name := range header {
		numberByName[name] = i
	}
	for i, name := range csvColumns {
		number, ok := numberByName[name]
		if !ok {
			return columns, fmt.Errorf("%s 열 없음(otp/osm/extract_rail.py 를 다시 돌린다)", name)
		}
		columns[i] = number
	}
	return columns, nil
}

func (ix *Index) add(track segment) {
	lengthMeters := geo.DistanceMeters(track.start.Latitude, track.start.Longitude,
		track.end.Latitude, track.end.Longitude)
	steps := int(lengthMeters/stepMeters) + 1
	var last cell
	for i := 0; i <= steps; i++ {
		ratio := float64(i) / float64(steps)
		at := cellOf(geo.Point{
			Latitude:  track.start.Latitude + (track.end.Latitude-track.start.Latitude)*ratio,
			Longitude: track.start.Longitude + (track.end.Longitude-track.start.Longitude)*ratio,
		})
		if i == 0 || at != last {
			ix.segments[at] = append(ix.segments[at], track)
		}
		last = at
	}
}

func cellOf(point geo.Point) cell {
	return cell{int(math.Floor(point.Latitude / cellDegrees)), int(math.Floor(point.Longitude / cellDegrees))}
}

// Len 은 격자에 적힌 선분 수다.
func (ix *Index) Len() int {
	count := 0
	for _, segments := range ix.segments {
		count += len(segments)
	}
	return count
}

// CoversAll 은 모든 점이 지상 선로에서 nearMeters 안에 있는지다. 점이 없으면 거짓이다.
func (ix *Index) CoversAll(points []geo.Point) bool {
	for _, point := range points {
		if !ix.covers(point) {
			return false
		}
	}
	return len(points) > 0
}

func (ix *Index) covers(point geo.Point) bool {
	center := cellOf(point)
	for i := -1; i <= 1; i++ {
		for j := -1; j <= 1; j++ {
			for _, track := range ix.segments[cell{center.latitude + i, center.longitude + j}] {
				if geo.DistanceToSegmentMeters(point, track.start, track.end) <= nearMeters {
					return true
				}
			}
		}
	}
	return false
}
