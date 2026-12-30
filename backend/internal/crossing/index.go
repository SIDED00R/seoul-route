// Package crossing 은 도보·따릉이 구간이 건너는 횡단보도를 찾고 신호 대기 기댓값을 준다.
// 입력은 otp/osm/extract_crossings.py 가 만든 crossings.csv(횡단보도 양 끝 좌표와 신호 유무, 횡단보도 둘레의 지상 차도와
// 도로 아래 보행로 선분)다.
package crossing

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// 건넘 판정 기준. TMap 보행자 경로의 횡단보도와 대조해 정했고, 다시 정하는 방법은 docs/crossing-wait.md 에 있다.
const (
	// sideMeters: 경로가 횡단보도에서 옆으로 이만큼 떨어져 있어도 그 횡단보도로 건넌다고 본다. OTP 경로는 도로
	// 가운데선이나 그래프용 보행선(otp/osm/split_sidewalks.py)을 따라가 실제 횡단보도와 어긋난다.
	sideMeters = 25.0
	// endRatio: 횡단보도 길이의 이 비율까지를 끝으로 본다. 한쪽 끝에서 반대쪽 끝으로 넘어가야 건넌 것이다.
	endRatio = 0.3
	// mergeMeters: 나란한 두 횡단보도를 건넌 구간 사이가 이보다 짧으면 하나로 센다(교통섬으로 나뉜 횡단보도).
	mergeMeters  = 15.0
	sampleMeters = 2.0
	// roadMeters: 경로가 차도 가운데선에서 이 거리 안에 들면 그 차도를 지난 것이다. 경로 좌표의 내림(약 1m)과 표본 간격을
	// 더한 값이다. 큰길 옆 보행선(가운데선에서 7m)은 닿지 않고, 다리와 굴의 보행선(0.5m)은 닿는다.
	roadMeters = 3.0
)

// 모든 신호 횡단보도에 가정하는 신호 주기와 녹색 시간(docs/crossing-wait.md).
const (
	cycleSeconds = 130.0
	greenSeconds = 30.0
)

const cellDegrees = 0.001

// parallelCosine 은 두 선을 나란하다고 볼 각도(30도)의 코사인이다.
const parallelCosine = 0.866

// ExpectedWaitSeconds 는 임의 시각에 도착했을 때의 신호 대기 기대값(초)이다. 값은 38.
var ExpectedWaitSeconds = math.Round(
	(cycleSeconds - greenSeconds) * (cycleSeconds - greenSeconds) / (2 * cycleSeconds))

// Crosswalk 는 횡단보도 하나의 양 끝과 신호 유무다.
type Crosswalk struct {
	Start, End geo.Point
	Signalized bool
}

// Crossing 은 경로가 횡단보도를 한 번 건너는 구간이다. 거리는 경로선 시작부터 잰다.
type Crossing struct {
	Start                  geo.Point // 건너기 시작하는 경로 위의 점
	StartMeters, EndMeters float64
	Signalized             bool
}

// CountSignalized 는 신호가 있는 횡단 수.
func CountSignalized(crossings []Crossing) int {
	count := 0
	for _, crossing := range crossings {
		if crossing.Signalized {
			count++
		}
	}
	return count
}

// Segment 는 이어진 두 점이다.
type Segment [2]geo.Point

// Index 는 횡단보도와 차도를 가운데 점 기준 격자로 담는다. 격자 한 칸은 위경도 0.001도(약 111m×89m).
type Index struct {
	crosswalks  []Crosswalk
	cells       map[[2]int][]int     // 칸 → 횡단보도 번호
	roads       map[[2]int][]Segment // 칸 → 지상 차도
	underpasses map[[4]int]bool      // 도로 아래 보행로 선분(segmentKey)
}

func cellOf(point geo.Point) [2]int {
	return [2]int{int(math.Floor(point.Latitude / cellDegrees)), int(math.Floor(point.Longitude / cellDegrees))}
}

// middleCell 은 선분 가운데 점의 칸이다.
func middleCell(start, end geo.Point) [2]int {
	return cellOf(geo.Point{Latitude: (start.Latitude + end.Latitude) / 2,
		Longitude: (start.Longitude + end.Longitude) / 2})
}

// segmentKey 는 선분 양 끝의 위도·경도를 경로선 좌표 단위(0.00001도) 정수로 바꾼 값이다.
func segmentKey(start, end geo.Point) [4]int {
	var key [4]int
	for i, degrees := range []float64{start.Latitude, start.Longitude, end.Latitude, end.Longitude} {
		key[i] = int(math.Round(degrees * 1e5))
	}
	return key
}

// New 는 횡단보도 목록으로 색인을 만든다. roads 는 횡단보도 둘레의 지상 차도를 칸보다 짧게 자른 선분이고, underpasses 는
// 도로 아래를 지나 횡단보도를 건너지 않는 보행로 선분이다.
func New(crosswalks []Crosswalk, roads []Segment, underpasses ...Segment) *Index {
	index := &Index{crosswalks: crosswalks, cells: map[[2]int][]int{}, roads: map[[2]int][]Segment{},
		underpasses: map[[4]int]bool{}}
	for _, segment := range underpasses {
		index.underpasses[segmentKey(segment[0], segment[1])] = true
		index.underpasses[segmentKey(segment[1], segment[0])] = true
	}
	for _, road := range roads {
		cell := middleCell(road[0], road[1])
		index.roads[cell] = append(index.roads[cell], road)
	}
	for number, crosswalk := range crosswalks {
		cell := middleCell(crosswalk.Start, crosswalk.End)
		index.cells[cell] = append(index.cells[cell], number)
	}
	return index
}

// Len 은 담긴 횡단보도 수.
func (ix *Index) Len() int { return len(ix.crosswalks) }

// csvColumns 는 crossings.csv 에서 읽는 열이다. parseCrosswalk 와 Load 가 이 순서로 쓴다.
var csvColumns = [6]string{"start_lat", "start_lon", "end_lat", "end_lon", "signal", "kind"}

// Load 는 crossings.csv 를 읽는다. kind 가 road 인 행은 지상 차도, underpass 인 행은 도로 아래 보행로 선분이다.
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
	if len(records) == 0 {
		return nil, fmt.Errorf("%s: 헤더 없음", path)
	}
	columnByName := map[string]int{}
	for i, name := range records[0] {
		columnByName[name] = i
	}
	var columns [6]int
	for i, name := range csvColumns {
		column, ok := columnByName[name]
		if !ok {
			return nil, fmt.Errorf("%s: %s 열 없음(otp/osm/extract_crossings.py 를 다시 돌린다)", path, name)
		}
		columns[i] = column
	}
	index, err := parseRows(records[1:], columns)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return index, nil
}

// parseRows 의 columns 는 csvColumns 의 열 번호다. 차도 행이 없으면 모든 횡단을 놓치므로 오류로 돌려준다.
func parseRows(records [][]string, columns [6]int) (*Index, error) {
	var crosswalks []Crosswalk
	var roads, underpasses []Segment
	for _, record := range records {
		crosswalk, err := parseCrosswalk(record, columns)
		if err != nil {
			return nil, fmt.Errorf("%v: %w", record, err)
		}
		switch record[columns[5]] {
		case "road":
			roads = append(roads, Segment{crosswalk.Start, crosswalk.End})
		case "underpass":
			underpasses = append(underpasses, Segment{crosswalk.Start, crosswalk.End})
		default:
			crosswalks = append(crosswalks, crosswalk)
		}
	}
	if len(crosswalks) > 0 && len(roads) == 0 {
		return nil, errors.New("차도 행 없음(otp/osm/extract_crossings.py 를 다시 돌린다)")
	}
	return New(crosswalks, roads, underpasses...), nil
}

// parseCrosswalk 의 columns 는 csvColumns 의 열 번호다.
func parseCrosswalk(record []string, columns [6]int) (Crosswalk, error) {
	var degrees [4]float64
	for i := range degrees {
		value, err := strconv.ParseFloat(record[columns[i]], 64)
		if err != nil {
			return Crosswalk{}, err
		}
		degrees[i] = value
	}
	return Crosswalk{Start: geo.Point{Latitude: degrees[0], Longitude: degrees[1]},
		End: geo.Point{Latitude: degrees[2], Longitude: degrees[3]}, Signalized: record[columns[4]] == "1"}, nil
}

// Find 는 폴리라인이 건너는 횡단보도를 지나는 순서로 돌려준다.
func (ix *Index) Find(polyline string) []Crossing {
	return ix.FindAlong(geo.DecodePolyline(polyline))
}

// passage 는 경로가 횡단보도 하나의 옆 sideMeters 안을 지나는 동안의 상태다.
type passage struct {
	sampleIndex int // 마지막으로 본 표본
	end         int // 마지막으로 있던 횡단보도 끝(시작 쪽 -1, 끝 쪽 1). 아직 없으면 0
	leftIndex   int // 그 끝에 마지막으로 있던 표본
}

// directedCrossing 은 합치기 전의 횡단과 횡단보도 번호다.
type directedCrossing struct {
	Crossing
	number int
}

// FindAlong 은 점 목록(경로)에 대해 Find 와 같다.
func (ix *Index) FindAlong(path []geo.Point) []Crossing {
	var found []directedCrossing
	passages := map[int]passage{}
	samples := ix.samplesAlong(path)
	for i, at := range samples {
		if at.belowRoad {
			continue
		}
		for _, number := range ix.near(at.point) {
			crosswalk := ix.crosswalks[number]
			end, beside := crosswalk.endAt(at.point)
			if !beside {
				delete(passages, number)
				continue
			}
			state := passages[number]
			if state.sampleIndex != i-1 { // 멀어졌다가 돌아왔다
				state = passage{}
			}
			if end != 0 {
				if state.end == -end && ix.crossesRoad(samples, state.leftIndex, i, crosswalk) {
					left := samples[state.leftIndex]
					found = append(found, directedCrossing{Crossing{Start: left.point, StartMeters: left.meters,
						EndMeters: at.meters, Signalized: crosswalk.Signalized}, number})
				}
				state.end, state.leftIndex = end, i
			}
			state.sampleIndex = i
			passages[number] = state
		}
	}
	return ix.merge(found)
}

// crossesRoad 는 표본 first 에서 last 까지와 그 앞뒤로 횡단보도 옆을 지나는 동안 횡단보도와 나란하지 않은 지상 차도에
// 닿는지. 삼거리나 지하차도 위에서 길 건너편 횡단보도와 나란히 걷기만 한 것을 가려낸다.
func (ix *Index) crossesRoad(samples []sample, first, last int, crosswalk Crosswalk) bool {
	for first > 0 && !samples[first-1].belowRoad && crosswalk.spans(samples[first-1].point) {
		first--
	}
	for last < len(samples)-1 && !samples[last+1].belowRoad && crosswalk.spans(samples[last+1].point) {
		last++
	}
	for _, at := range samples[first : last+1] {
		for _, road := range nearby(ix.roads, at.point) {
			if geo.DistanceToSegmentMeters(at.point, road[0], road[1]) <= roadMeters &&
				!parallel(road, crosswalk.line()) {
				return true
			}
		}
	}
	return false
}

// near 는 가운데 점이 point 의 칸과 둘레 여덟 칸에 있는 횡단보도 번호.
func (ix *Index) near(point geo.Point) []int { return nearby(ix.cells, point) }

// nearby 는 point 의 칸과 둘레 여덟 칸에 담긴 것.
func nearby[T any](cells map[[2]int][]T, point geo.Point) []T {
	cell := cellOf(point)
	var found []T
	for row := cell[0] - 1; row <= cell[0]+1; row++ {
		for column := cell[1] - 1; column <= cell[1]+1; column++ {
			found = append(found, cells[[2]int{row, column}]...)
		}
	}
	return found
}

// merge 는 같은 도로를 한 번에 건너며 여러 횡단보도에 걸린 것(교차로 양쪽, 교통섬으로 나뉜 것)을 하나로 합친다.
func (ix *Index) merge(found []directedCrossing) []Crossing {
	sort.SliceStable(found, func(i, j int) bool { return found[i].StartMeters < found[j].StartMeters })
	var merged []Crossing
	last := 0 // merged 의 마지막 횡단에 합친 횡단보도 번호
	for _, next := range found {
		if len(merged) > 0 {
			previous := &merged[len(merged)-1]
			gapMeters := next.StartMeters - previous.EndMeters
			if gapMeters <= 0 || gapMeters < mergeMeters &&
				parallel(ix.crosswalks[last].line(), ix.crosswalks[next.number].line()) {
				previous.EndMeters = math.Max(previous.EndMeters, next.EndMeters)
				previous.Signalized = previous.Signalized || next.Signalized
				last = next.number
				continue
			}
		}
		merged, last = append(merged, next.Crossing), next.number
	}
	return merged
}

// endAt 은 point 가 횡단보도의 어느 끝에 있는지(시작 쪽 -1, 끝 쪽 1, 가운데 0)와 옆 sideMeters 안에 있는지.
func (c Crosswalk) endAt(point geo.Point) (int, bool) {
	ratio, beside := c.ratioAt(point)
	switch {
	case !beside:
		return 0, false
	case ratio <= endRatio:
		return -1, true
	case ratio >= 1-endRatio:
		return 1, true
	default:
		return 0, true
	}
}

// spans 는 point 가 횡단보도 옆 sideMeters 안에 있고 양 끝 사이에 있는지.
func (c Crosswalk) spans(point geo.Point) bool {
	ratio, beside := c.ratioAt(point)
	return beside && ratio >= 0 && ratio <= 1
}

// ratioAt 은 point 에서 횡단보도에 내린 수선이 시작에서 길이의 몇 배 자리에 닿는지와, 옆 sideMeters 안에 있는지.
func (c Crosswalk) ratioAt(point geo.Point) (float64, bool) {
	lineX, lineY := planeMeters(c.Start, c.End)
	pointX, pointY := planeMeters(c.Start, point)
	lengthMeters := math.Hypot(lineX, lineY)
	if lengthMeters == 0 || math.Abs(pointY*lineX-pointX*lineY)/lengthMeters > sideMeters {
		return 0, false
	}
	return (pointX*lineX + pointY*lineY) / (lengthMeters * lengthMeters), true
}

func (c Crosswalk) line() Segment { return Segment{c.Start, c.End} }

func parallel(first, second Segment) bool {
	firstX, firstY := planeMeters(first[0], first[1])
	secondX, secondY := planeMeters(second[0], second[1])
	return math.Abs(firstX*secondX+firstY*secondY) >
		parallelCosine*math.Hypot(firstX, firstY)*math.Hypot(secondX, secondY)
}

// planeMeters 는 from 에서 to 까지의 동쪽·북쪽 거리(m). 서울 위도의 등장방형 근사(오차 0.5% 미만).
func planeMeters(from, to geo.Point) (float64, float64) {
	return (to.Longitude - from.Longitude) * 111320.0 * math.Cos(from.Latitude*math.Pi/180),
		(to.Latitude - from.Latitude) * 110574.0
}

// sample 은 경로 위의 한 점과 경로 시작부터의 거리다.
type sample struct {
	point     geo.Point
	meters    float64
	belowRoad bool // 도로 아래 보행로 위의 점
}

// samplesAlong 은 경로를 sampleMeters 이하 간격의 점으로 나눈다. 거리는 안내 단계의 위치를 재는 stepStartMeters
// (otp/crosswalk_steps.go)와 같은 함수로 재야 회전과 횡단의 순서가 맞는다.
func (ix *Index) samplesAlong(path []geo.Point) []sample {
	if len(path) == 0 {
		return nil
	}
	samples := []sample{{point: path[0]}}
	walkedMeters := 0.0
	for i := 1; i < len(path); i++ {
		first, second := path[i-1], path[i]
		lengthMeters := geo.DistanceMeters(first.Latitude, first.Longitude, second.Latitude, second.Longitude)
		belowRoad := ix.underpasses[segmentKey(first, second)]
		count := int(math.Ceil(lengthMeters / sampleMeters))
		for step := 1; step <= count; step++ {
			fraction := float64(step) / float64(count)
			samples = append(samples, sample{point: geo.Point{
				Latitude:  first.Latitude + (second.Latitude-first.Latitude)*fraction,
				Longitude: first.Longitude + (second.Longitude-first.Longitude)*fraction,
			}, meters: walkedMeters + lengthMeters*fraction, belowRoad: belowRoad})
		}
		walkedMeters += lengthMeters
	}
	return samples
}
