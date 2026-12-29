package build

import (
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/geo"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// 버스 경로선(shape) 상수. 서울 버스 API 의 노선 경로(getRoutePath)로 잰 값이라 노선 경로나 정류장 좌표 출처가 바뀌면 다시
// 잰다. 경로에서 busSnapMeters 보다 먼 정류장이 어긋난 정류장이고, busMaxOffStops·busFarMeters 는 그래도 경로를 쓰는
// 한계다(busMatchesUsable). busWindowFactor·busWindowSlackMeters 는 다음 정류장을 찾는 탐색 창이다(matchBusStops).
const (
	busSnapMeters        = 100.0
	busMaxOffStops       = 1
	busFarMeters         = 300.0
	busWindowFactor      = 2.0
	busWindowSlackMeters = 500.0
)

// busPath 는 노선 경로 하나와 그 위에 붙인 노선의 정류장들이다. 점이 둘보다 적으면 정류장을 붙이지 않는다.
type busPath struct {
	points           []geo.Point
	cumulativeMeters []float64
	matches          []busStopMatch
}

func newBusPath(path []seoulbus.PathPoint, stops []seoulbus.Stop) busPath {
	points := busPathPoints(path)
	if len(points) < 2 {
		return busPath{}
	}
	cumulativeMeters := geo.CumulativeMeters(points)
	return busPath{points, cumulativeMeters, matchBusStops(points, cumulativeMeters, stops)}
}

// busStopMatch 는 정류장 하나가 노선 경로 위에 붙은 자리다.
type busStopMatch struct {
	alongMeters    float64 // 경로 시작부터 따라간 거리
	distanceMeters float64 // 정류장에서 경로까지 거리
}

func busPathPoints(path []seoulbus.PathPoint) []geo.Point {
	points := make([]geo.Point, 0, len(path))
	for _, pathPoint := range path {
		latitude, err1 := strconv.ParseFloat(strings.TrimSpace(pathPoint.Latitude), 64)
		longitude, err2 := strconv.ParseFloat(strings.TrimSpace(pathPoint.Longitude), 64)
		// 좌표계가 다른 값(TM 좌표가 gpsX 에 온 노선이 있다)은 버린다(실측).
		if err1 != nil || err2 != nil || latitude < 30 || latitude > 45 || longitude < 120 || longitude > 135 {
			continue
		}
		point := geo.Point{Latitude: latitude, Longitude: longitude}
		if count := len(points); count > 0 && points[count-1] == point { // API 는 같은 점을 연달아 주기도 한다(실측)
			continue
		}
		points = append(points, point)
	}
	return points
}

// matchBusStops 는 정류장을 순서대로 경로 위에 붙인다. 붙는 자리는 앞 정류장보다 뒤로 가지 않고, 앞 정류장 자리에서
// 구간거리(fullSectDist)×busWindowFactor+busWindowSlackMeters 안에서만 찾는다.
func matchBusStops(points []geo.Point, cumulativeMeters []float64, stops []seoulbus.Stop) []busStopMatch {
	out := make([]busStopMatch, len(stops))
	segment, along := 0, 0.0
	for i, stop := range stops {
		point := geo.Point{Latitude: parseFloat(stop.Latitude), Longitude: parseFloat(stop.Longitude)}
		limit := along + busWindowSlackMeters
		if i > 0 {
			limit += parseFloat(stop.SectionDistance) * busWindowFactor
		}
		best := busStopMatch{alongMeters: along, distanceMeters: -1}
		bestSegment := segment
		for k := segment; k < len(points)-1 && (cumulativeMeters[k] <= limit || best.distanceMeters < 0); k++ {
			meters, fraction := geo.Project(point, points[k], points[k+1])
			alongMeters := cumulativeMeters[k] + fraction*(cumulativeMeters[k+1]-cumulativeMeters[k])
			if alongMeters >= along && (best.distanceMeters < 0 || meters < best.distanceMeters) {
				best, bestSegment = busStopMatch{alongMeters: alongMeters, distanceMeters: meters}, k
			}
		}
		if best.distanceMeters < 0 { // 경로가 앞 정류장 자리에서 끝났다
			best.distanceMeters = geo.DistanceMeters(point, points[len(points)-1])
		}
		out[i] = best
		segment, along = bestSegment, best.alongMeters
	}
	return out
}

// busShape 는 한 방향의 기록 정류장(inside, 정류장 번호)이 지나는 경로선과 정류장별 shape_dist_traveled 를 만든다.
// 경로를 쓸 수 없으면(busMatchesUsable) false 이고 그 방향은 shape 없이 둔다.
func busShape(path busPath, stops []seoulbus.Stop, inside []int) (
	shape []geo.Point, distancesMeters []float64, ok bool) {
	points, cumulativeMeters, matches := path.points, path.cumulativeMeters, path.matches
	if len(points) < 2 || len(inside) < 2 || !busMatchesUsable(matches, inside) {
		return nil, nil, false
	}
	first, last := inside[0], inside[len(inside)-1]
	at := make([]int, len(inside)) // 정류장마다 그 정류장 자리인 shape 점의 번호
	k := 0
	for position, i := range inside {
		for ; k < len(points) && cumulativeMeters[k] < matches[i].alongMeters; k++ {
			if cumulativeMeters[k] > matches[first].alongMeters {
				shape = append(shape, points[k])
			}
		}
		on := pointAt(points, cumulativeMeters, matches[i].alongMeters)
		stop := geo.Point{Latitude: parseFloat(stops[i].Latitude), Longitude: parseFloat(stops[i].Longitude)}
		isOff := matches[i].distanceMeters > busSnapMeters
		shape, at[position] = appendStopPoints(shape, on, stop, isOff, i == first, i == last)
	}
	// 거리는 shape 점을 이어 잰 값에서 읽는다 — shapes.txt 의 shape_dist_traveled 와 같은 계산이라 마지막 정류장이
	// shape 길이를 넘지 않는다.
	shapeCumulativeMeters := geo.CumulativeMeters(shape)
	distancesMeters = make([]float64, len(inside))
	for position := range inside {
		distancesMeters[position] = shapeCumulativeMeters[at[position]]
	}
	return shape, distancesMeters, true
}

// appendStopPoints 는 정류장 하나를 지나는 점을 shape 에 잇고 그 정류장 자리인 점의 번호를 돌려준다. on 은 정류장이 경로에 붙은
// 자리다. 어긋난 정류장(isOff)은 railStopSnapMeters 와 같은 이유로 경로선이 그 좌표를 들렀다 가게 하고, 양 끝이면 끝에 붙인다.
func appendStopPoints(shape []geo.Point, on, stop geo.Point, isOff, isFirst, isLast bool) ([]geo.Point, int) {
	next := len(shape)
	switch {
	case !isOff:
		return append(shape, on), next
	case isFirst:
		return append(shape, stop, on), next
	case isLast:
		return append(shape, on, stop), next + 1
	default:
		return append(shape, on, stop, on), next + 1
	}
}

// busMatchesUsable 은 기록 정류장(inside)의 붙은 자리로 shape 를 만들 수 있는지 본다: busFarMeters 보다 먼 정류장이 없고,
// 어긋난 정류장이 busMaxOffStops 이하이고(양 끝은 차고지 기점일 수 있어 세지 않는다), 붙은 자리가 앞 정류장보다 나아간다.
func busMatchesUsable(matches []busStopMatch, inside []int) bool {
	first, last := inside[0], inside[len(inside)-1]
	offStopCount := 0
	for position, i := range inside {
		if matches[i].distanceMeters > busFarMeters {
			return false
		}
		if matches[i].distanceMeters > busSnapMeters && i != first && i != last {
			if offStopCount++; offStopCount > busMaxOffStops {
				return false
			}
		}
		if position > 0 && matches[i].alongMeters <= matches[inside[position-1]].alongMeters {
			return false
		}
	}
	return true
}

// pointAt 은 경로를 alongMeters 만큼 따라간 자리의 점.
func pointAt(points []geo.Point, cumulativeMeters []float64, alongMeters float64) geo.Point {
	for k := 1; k < len(points); k++ {
		if alongMeters <= cumulativeMeters[k] {
			if cumulativeMeters[k] == cumulativeMeters[k-1] {
				return points[k]
			}
			return geo.Lerp(points[k-1], points[k],
				(alongMeters-cumulativeMeters[k-1])/(cumulativeMeters[k]-cumulativeMeters[k-1]))
		}
	}
	return points[len(points)-1]
}

// shapeRows 는 shapes.txt 행(shape_id, lat, lon, sequence, shape_dist_traveled)을 만든다. 쓰는 자릿수에서 앞 점과 좌표가
// 같은 점(정류장이 붙은 자리가 경로의 꼭짓점과 겹칠 때)은 뺀다 — 거리가 같은 점이 연달아 나오지 않게.
func shapeRows(id string, points []geo.Point) [][]string {
	cumulativeMeters := geo.CumulativeMeters(points)
	rows := make([][]string, 0, len(points))
	for i, point := range points {
		latitude, longitude := formatCoordinate(point.Latitude), formatCoordinate(point.Longitude)
		if count := len(rows); count > 0 && rows[count-1][1] == latitude && rows[count-1][2] == longitude {
			if i == len(points)-1 { // 마지막 정류장의 거리는 빠지는 이 점의 값이다 — 남는 점이 그 거리를 갖는다
				rows[count-1][4] = formatDistance(cumulativeMeters[i])
			}
			continue
		}
		rows = append(rows, []string{id, latitude, longitude, strconv.Itoa(len(rows) + 1),
			formatDistance(cumulativeMeters[i])})
	}
	return rows
}
