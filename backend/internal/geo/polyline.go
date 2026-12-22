package geo

import (
	"math"
	"strings"
)

// DecodePolyline 은 Google encoded polyline(정밀도 1e-5, OTP legGeometry.points)을 점 목록으로 푼다.
// 형식이 깨지면 그때까지 푼 점만 돌려준다.
func DecodePolyline(encoded string) []Point {
	var out []Point
	latitudeHundredThousandthDegrees, longitudeHundredThousandthDegrees := 0, 0
	i := 0
	next := func() (int, bool) {
		result, shift := 0, 0
		for {
			if i >= len(encoded) {
				return 0, false
			}
			chunk := int(encoded[i]) - 63
			i++
			result |= (chunk & 0x1f) << shift
			shift += 5
			if chunk < 0x20 {
				break
			}
		}
		if result&1 != 0 {
			return ^(result >> 1), true
		}
		return result >> 1, true
	}
	for i < len(encoded) {
		deltaLatitudeHundredThousandthDegrees, ok := next()
		if !ok {
			break
		}
		deltaLongitudeHundredThousandthDegrees, ok := next()
		if !ok {
			break
		}
		latitudeHundredThousandthDegrees += deltaLatitudeHundredThousandthDegrees
		longitudeHundredThousandthDegrees += deltaLongitudeHundredThousandthDegrees
		out = append(out, Point{
			Latitude:  float64(latitudeHundredThousandthDegrees) / 1e5,
			Longitude: float64(longitudeHundredThousandthDegrees) / 1e5,
		})
	}
	return out
}

// EncodePolyline 은 점 목록을 Google encoded polyline(정밀도 1e-5)으로 인코딩한다. DecodePolyline 의 역이다.
func EncodePolyline(points []Point) string {
	var builder strings.Builder
	put := func(value int) {
		shifted := value << 1
		if value < 0 {
			shifted = ^shifted
		}
		for shifted >= 0x20 {
			builder.WriteByte(byte((0x20 | (shifted & 0x1f)) + 63))
			shifted >>= 5
		}
		builder.WriteByte(byte(shifted + 63))
	}
	previousLatitude, previousLongitude := 0, 0
	for _, point := range points {
		latitude, longitude := int(math.Round(point.Latitude*1e5)), int(math.Round(point.Longitude*1e5))
		put(latitude - previousLatitude)
		put(longitude - previousLongitude)
		previousLatitude, previousLongitude = latitude, longitude
	}
	return builder.String()
}
