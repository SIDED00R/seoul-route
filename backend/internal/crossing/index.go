package crossing

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
)

// 경로와 8m 안의 신호를 찾고, 15m 안의 연속 신호는 하나로 합친다.
const (
	MatchRadiusMeters = 8.0
	MergeMeters       = 15.0
	CycleSeconds      = 130.0
	GreenSeconds      = 30.0
)

// ExpectedWaitSeconds 는 임의 시각에 도착했을 때의 신호 대기 기대값(초)이다. 값은 38.
var ExpectedWaitSeconds = math.Round(
	(CycleSeconds - GreenSeconds) * (CycleSeconds - GreenSeconds) / (2 * CycleSeconds))

// Index 는 신호 횡단보도 좌표를 격자로 담는다. 격자 한 칸은 위경도 0.001도(약 111m×89m).
type Index struct {
	cells map[[2]int][]Point
	count int
}

const cellDegrees = 0.001

func cellOf(point Point) [2]int {
	return [2]int{int(math.Floor(point.Latitude / cellDegrees)), int(math.Floor(point.Longitude / cellDegrees))}
}

// New 는 점 목록으로 색인을 만든다.
func New(points []Point) *Index {
	index := &Index{cells: map[[2]int][]Point{}}
	for _, point := range points {
		cell := cellOf(point)
		index.cells[cell] = append(index.cells[cell], point)
		index.count++
	}
	return index
}

// Len 은 담긴 횡단보도 수.
func (ix *Index) Len() int { return ix.count }

// Load 는 crossings.csv(lat, lon, …)를 읽는다.
func Load(path string) (*Index, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: 헤더 없음: %w", path, err)
	}
	latitudeColumn, longitudeColumn := -1, -1
	for i, name := range header {
		switch name {
		case "lat":
			latitudeColumn = i
		case "lon":
			longitudeColumn = i
		}
	}
	if latitudeColumn < 0 || longitudeColumn < 0 {
		return nil, fmt.Errorf("%s: lat/lon 열 없음", path)
	}
	var points []Point
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		latitude, err1 := strconv.ParseFloat(record[latitudeColumn], 64)
		longitude, err2 := strconv.ParseFloat(record[longitudeColumn], 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%s: 좌표 파싱 실패: %v", path, record)
		}
		points = append(points, Point{Latitude: latitude, Longitude: longitude})
	}
	return New(points), nil
}

// Count 는 폴리라인이 MatchRadiusMeters 안으로 지나는 신호 횡단보도 수. 같은 노드는 한 번, MergeMeters 안에 붙은 노드들은
// 하나로 센다(중앙분리대 양쪽 노드).
func (ix *Index) Count(polyline string) int {
	return ix.CountAlong(DecodePolyline(polyline))
}

// CountAlong 은 점 목록(경로)에 대해 Count 와 같다.
func (ix *Index) CountAlong(path []Point) int {
	if ix == nil || len(path) < 2 {
		return 0
	}
	// 붙어 있는 노드 병합
	var kept []Point
	for _, hit := range ix.hitsAlong(path) {
		merged := false
		for _, keptPoint := range kept {
			if distanceMeters(hit, keptPoint) <= MergeMeters {
				merged = true
				break
			}
		}
		if !merged {
			kept = append(kept, hit)
		}
	}
	return len(kept)
}

// hitsAlong 은 경로에서 MatchRadiusMeters 안에 있는 횡단보도 노드를 겹치지 않게 모은다.
func (ix *Index) hitsAlong(path []Point) []Point {
	var hits []Point
	seenCell := map[[2]int]bool{}
	for i := 1; i < len(path); i++ {
		first, second := path[i-1], path[i]
		// 구간의 양 끝 셀 사각형(±1 셀)을 훑는다. 구간이 한 셀(약 100m)보다 길 수 있어 범위를 양 끝으로 잡는다.
		firstCell, secondCell := cellOf(first), cellOf(second)
		lowX, highX := minInt(firstCell[0], secondCell[0])-1, maxInt(firstCell[0], secondCell[0])+1
		lowY, highY := minInt(firstCell[1], secondCell[1])-1, maxInt(firstCell[1], secondCell[1])+1
		for x := lowX; x <= highX; x++ {
			for y := lowY; y <= highY; y++ {
				for _, point := range ix.cells[[2]int{x, y}] {
					if segmentDistanceMeters(point, first, second) > MatchRadiusMeters {
						continue
					}
					cell := [2]int{int(point.Latitude * 1e6), int(point.Longitude * 1e6)}
					if seenCell[cell] {
						continue
					}
					seenCell[cell] = true
					hits = append(hits, point)
				}
			}
		}
	}
	return hits
}

// segmentDistanceMeters 는 점 point 에서 선분 first-second 까지의 거리(m). 서울 위도의 등장방형 근사(오차 0.1% 미만).
func segmentDistanceMeters(point, first, second Point) float64 {
	metersPerLongitudeDegree := 111320.0 * math.Cos(first.Latitude*math.Pi/180)
	metersPerLatitudeDegree := 110574.0
	pointX := (point.Longitude - first.Longitude) * metersPerLongitudeDegree
	pointY := (point.Latitude - first.Latitude) * metersPerLatitudeDegree
	secondX := (second.Longitude - first.Longitude) * metersPerLongitudeDegree
	secondY := (second.Latitude - first.Latitude) * metersPerLatitudeDegree
	lengthSquared := secondX*secondX + secondY*secondY
	fraction := 0.0
	if lengthSquared > 0 {
		fraction = (pointX*secondX + pointY*secondY) / lengthSquared
		if fraction < 0 {
			fraction = 0
		} else if fraction > 1 {
			fraction = 1
		}
	}
	deltaX, deltaY := pointX-fraction*secondX, pointY-fraction*secondY
	return math.Sqrt(deltaX*deltaX + deltaY*deltaY)
}

func distanceMeters(first, second Point) float64 { return segmentDistanceMeters(first, second, second) }

func minInt(first, second int) int {
	if first < second {
		return first
	}
	return second
}

func maxInt(first, second int) int {
	if first > second {
		return first
	}
	return second
}
