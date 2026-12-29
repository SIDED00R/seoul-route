// Package geo 는 경로선(shape) 계산에 쓰는 좌표 연산이다.
package geo

import "math"

type Point struct{ Latitude, Longitude float64 }

// DistanceMeters 는 두 점 사이 거리(m). 등장방형 근사라 수십 km 안에서만 쓴다.
func DistanceMeters(first, second Point) float64 {
	const earthRadiusMeters = 6371000.0
	x := (second.Longitude - first.Longitude) * math.Pi / 180 * math.Cos((first.Latitude+second.Latitude)/2*math.Pi/180)
	y := (second.Latitude - first.Latitude) * math.Pi / 180
	return earthRadiusMeters * math.Hypot(x, y)
}

// CumulativeMeters 는 점마다 첫 점부터 선을 따라간 누적 거리(m).
func CumulativeMeters(points []Point) []float64 {
	cumulativeMeters := make([]float64, len(points))
	for i := 1; i < len(points); i++ {
		cumulativeMeters[i] = cumulativeMeters[i-1] + DistanceMeters(points[i-1], points[i])
	}
	return cumulativeMeters
}

// Project 는 point 를 선분 first-second 에 내린 점까지의 거리(m)와 그 점의 선분 위 위치(0~1).
func Project(point, first, second Point) (distanceMeters, fraction float64) {
	longitudeScale := math.Cos(point.Latitude * math.Pi / 180)
	firstX, firstY := (first.Longitude-point.Longitude)*longitudeScale, first.Latitude-point.Latitude
	secondX, secondY := (second.Longitude-point.Longitude)*longitudeScale, second.Latitude-point.Latitude
	deltaX, deltaY := secondX-firstX, secondY-firstY
	if lengthSquared := deltaX*deltaX + deltaY*deltaY; lengthSquared > 0 {
		fraction = math.Max(0, math.Min(1, -(firstX*deltaX+firstY*deltaY)/lengthSquared))
	}
	return DistanceMeters(point, Lerp(first, second, fraction)), fraction
}

// Lerp 는 first 와 second 사이 fraction(0~1) 위치의 점.
func Lerp(first, second Point, fraction float64) Point {
	return Point{
		first.Latitude + (second.Latitude-first.Latitude)*fraction,
		first.Longitude + (second.Longitude-first.Longitude)*fraction,
	}
}
