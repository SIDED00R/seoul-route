package build

import (
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/geo"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// 버스 경로선(shape) 상수. 서울 버스 API 의 노선 경로(getRoutePath)로 잰 값이고, 근거는
// docs/gtfs-generator.md 에 있다. 노선 경로나 정류장 좌표 출처가 바뀌면 다시 잰다.
//   - BusSnapMeters 100: 정류장이 경로에서 이보다 멀면 경로에서 어긋난 정류장으로 센다.
//   - BusMaxOffStops 1, BusFarMeters 300: 한 방향에서 어긋난 가운데 정류장이 이 수 이하이고, 양 끝을 포함한 모든
//     정류장이 BusFarMeters 안이면 경로를 쓴다. 양 끝 정류장(차고지 기점)은 어긋난 수에 세지 않는다.
//   - 탐색 창: 앞 정류장 위치에서 구간거리(fullSectDist)×BusWindowFactor+BusWindowSlackMeters 안에서만 다음 정류장을
//     찾는다.
const (
	BusSnapMeters        = 100.0
	BusMaxOffStops       = 1
	BusFarMeters         = 300.0
	BusWindowFactor      = 2.0
	BusWindowSlackMeters = 500.0
)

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
		// 좌표계가 다른 값(TM 좌표가 gpsX 에 온 노선이 있다)은 버린다.
		if err1 != nil || err2 != nil || latitude < 30 || latitude > 45 || longitude < 120 || longitude > 135 {
			continue
		}
		point := geo.Point{Latitude: latitude, Longitude: longitude}
		if count := len(points); count > 0 && points[count-1] == point { // API 는 같은 점을 연달아 주기도 한다
			continue
		}
		points = append(points, point)
	}
	return points
}

// matchBusStops 는 정류장을 순서대로 경로 위에 붙인다. 붙는 자리는 앞 정류장보다 뒤로 가지 않는다.
func matchBusStops(points []geo.Point, cumulative []float64, stops []seoulbus.Stop) []busStopMatch {
	out := make([]busStopMatch, len(stops))
	segment, along := 0, 0.0
	for i, stop := range stops {
		point := geo.Point{Latitude: parseFloat(stop.Latitude), Longitude: parseFloat(stop.Longitude)}
		limit := along + BusWindowSlackMeters
		if i > 0 {
			limit += parseFloat(stop.SectionDistance) * BusWindowFactor
		}
		best := busStopMatch{alongMeters: along, distanceMeters: -1}
		bestSegment := segment
		for k := segment; k < len(points)-1 && (cumulative[k] <= limit || best.distanceMeters < 0); k++ {
			meters, fraction := geo.Project(point, points[k], points[k+1])
			alongMeters := cumulative[k] + fraction*(cumulative[k+1]-cumulative[k])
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
// 어긋난 가운데 정류장이 BusMaxOffStops 보다 많거나, 어느 정류장이든 BusFarMeters 보다 멀거나, 붙은 자리가 앞 정류장보다
// 나아가지 않으면 false — 그 방향은 shape 없이 둔다. 어긋난 정류장은 경로선이 그 좌표를 들렀다 가게 한다(양 끝이면 끝에 붙인다):
// OTP 는 shape_dist_traveled 자리가 정류장에서 150m 넘게 떨어진 trip 을 통째로 직선으로 되돌린다(2.10 실측).
func busShape(points []geo.Point, cumulative []float64, matches []busStopMatch, stops []seoulbus.Stop, inside []int) (
	shape []geo.Point, dists []float64, ok bool) {
	if len(points) < 2 || len(inside) < 2 || !busMatchesUsable(matches, inside) {
		return nil, nil, false
	}
	first, last := inside[0], inside[len(inside)-1]
	at := make([]int, len(inside)) // 정류장마다 그 정류장 자리인 shape 점의 번호
	k := 0
	for position, i := range inside {
		for ; k < len(points) && cumulative[k] < matches[i].alongMeters; k++ {
			if cumulative[k] > matches[first].alongMeters {
				shape = append(shape, points[k])
			}
		}
		on := pointAt(points, cumulative, matches[i].alongMeters)
		stop := geo.Point{Latitude: parseFloat(stops[i].Latitude), Longitude: parseFloat(stops[i].Longitude)}
		switch {
		case matches[i].distanceMeters <= BusSnapMeters:
			shape = append(shape, on)
			at[position] = len(shape) - 1
		case i == first:
			shape = append(shape, stop, on)
			at[position] = len(shape) - 2
		default:
			shape = append(shape, on, stop)
			at[position] = len(shape) - 1
			if i != last {
				shape = append(shape, on)
			}
		}
	}
	// 거리는 shape 점을 이어 잰 값에서 읽는다 — shapes.txt 의 shape_dist_traveled 와 같은 계산이라 마지막 정류장이
	// shape 길이를 넘지 않는다.
	shapeCumulative := geo.Cumulative(shape)
	dists = make([]float64, len(inside))
	for position := range inside {
		dists[position] = shapeCumulative[at[position]]
	}
	return shape, dists, true
}

// busMatchesUsable 은 기록 정류장(inside)의 붙은 자리로 shape 를 만들 수 있는지 본다: BusFarMeters 보다 먼 정류장이 없고,
// 어긋난 가운데 정류장이 BusMaxOffStops 이하이고, 붙은 자리가 앞 정류장보다 나아간다.
func busMatchesUsable(matches []busStopMatch, inside []int) bool {
	first, last := inside[0], inside[len(inside)-1]
	offStopCount := 0
	for position, i := range inside {
		if matches[i].distanceMeters > BusFarMeters {
			return false
		}
		if matches[i].distanceMeters > BusSnapMeters && i != first && i != last {
			if offStopCount++; offStopCount > BusMaxOffStops {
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
func pointAt(points []geo.Point, cumulative []float64, alongMeters float64) geo.Point {
	for k := 1; k < len(points); k++ {
		if alongMeters <= cumulative[k] {
			if cumulative[k] == cumulative[k-1] {
				return points[k]
			}
			return geo.Lerp(points[k-1], points[k], (alongMeters-cumulative[k-1])/(cumulative[k]-cumulative[k-1]))
		}
	}
	return points[len(points)-1]
}

// shapeRows 는 shapes.txt 행(shape_id, lat, lon, sequence, shape_dist_traveled)을 만든다. 쓰는 자릿수에서 앞 점과 좌표가
// 같은 점(정류장이 붙은 자리가 경로의 꼭짓점과 겹칠 때)은 뺀다 — 거리가 같은 점이 연달아 나오지 않게.
func shapeRows(id string, points []geo.Point) [][]string {
	cumulative := geo.Cumulative(points)
	rows := make([][]string, 0, len(points))
	for i, point := range points {
		latitude, longitude := formatCoordinate(point.Latitude), formatCoordinate(point.Longitude)
		if count := len(rows); count > 0 && rows[count-1][1] == latitude && rows[count-1][2] == longitude {
			if i == len(points)-1 { // 마지막 정류장의 거리는 빠지는 이 점의 값이다 — 남는 점이 그 거리를 갖는다
				rows[count-1][4] = formatDistance(cumulative[i])
			}
			continue
		}
		rows = append(rows, []string{id, latitude, longitude, strconv.Itoa(len(rows) + 1), formatDistance(cumulative[i])})
	}
	return rows
}

// formatDistance: 좌표를 소수 6자리로 쓰므로 서로 다른 두 점은 약 0.08m 이상 떨어져 있다. 0.01m 단위면 이웃 점의 거리가 같아지지 않는다.
func formatDistance(meters float64) string { return strconv.FormatFloat(meters, 'f', 2, 64) }
