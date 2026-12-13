package geo

import "math"

// DistanceToPolygonMeters 는 점에서 다각형까지 거리(m)다. 점이 다각형 안이면 0.
// rings 는 GeoJSON Polygon 의 coordinates 처럼 [고리][점]{경도, 위도} 이고 첫 고리가 바깥, 나머지가 구멍이다.
// 수백 m 안의 거리만 쓰므로 점을 원점으로 한 평면(등장방형 근사)에서 잰다.
func DistanceToPolygonMeters(latitude, longitude float64, rings [][][2]float64) float64 {
	metersPerLongitudeDegree := 111320 * math.Cos(latitude*math.Pi/180)
	const metersPerLatitudeDegree = 110540.0
	inside := false
	best := math.Inf(1)
	for _, ring := range rings {
		for i := 1; i < len(ring); i++ {
			x1, y1 := (ring[i-1][0]-longitude)*metersPerLongitudeDegree, (ring[i-1][1]-latitude)*metersPerLatitudeDegree
			x2, y2 := (ring[i][0]-longitude)*metersPerLongitudeDegree, (ring[i][1]-latitude)*metersPerLatitudeDegree
			// 짝홀 규칙: 원점에서 +x 로 쏜 반직선이 변을 몇 번 가르는지. 구멍 고리도 같이 세면 구멍 안은 바깥이 된다.
			if (y1 > 0) != (y2 > 0) && x1-(x2-x1)*y1/(y2-y1) > 0 {
				inside = !inside
			}
			best = math.Min(best, segmentDistance(x1, y1, x2, y2))
		}
	}
	if inside {
		return 0
	}
	return best
}

// segmentDistance 는 원점에서 선분 (x1,y1)-(x2,y2) 까지 거리다.
func segmentDistance(x1, y1, x2, y2 float64) float64 {
	deltaX, deltaY := x2-x1, y2-y1
	fraction := 0.0
	if lengthSquared := deltaX*deltaX + deltaY*deltaY; lengthSquared > 0 {
		fraction = math.Max(0, math.Min(1, -(x1*deltaX+y1*deltaY)/lengthSquared))
	}
	return math.Hypot(x1+fraction*deltaX, y1+fraction*deltaY)
}
