// Package geo 는 좌표 사이 거리 계산이다.
package geo

import "math"

// DistanceMeters 는 두 좌표 사이 거리(m). 하버사인.
func DistanceMeters(latitude1, longitude1, latitude2, longitude2 float64) float64 {
	const earthRadiusMeters = 6371000.0
	latitude1Radians, latitude2Radians := latitude1*math.Pi/180, latitude2*math.Pi/180
	deltaLatitudeRadians, deltaLongitudeRadians := (latitude2-latitude1)*math.Pi/180, (longitude2-longitude1)*math.Pi/180
	sinHalfDeltaLatitude, sinHalfDeltaLongitude := math.Sin(deltaLatitudeRadians/2), math.Sin(deltaLongitudeRadians/2)
	haversine := sinHalfDeltaLatitude*sinHalfDeltaLatitude +
		math.Cos(latitude1Radians)*math.Cos(latitude2Radians)*sinHalfDeltaLongitude*sinHalfDeltaLongitude
	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(haversine))
}
