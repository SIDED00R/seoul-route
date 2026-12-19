// Package crossing 은 도보·따릉이 구간이 지나는 신호 횡단보도를 세고 기대 대기를 더한다.
// 입력은 otp/extract_crossings.py 가 서울 OSM 에서 뽑은 crossings.csv(신호 있는 횡단보도 노드 좌표).
package crossing

// Point 는 위경도(도).
type Point struct{ Latitude, Longitude float64 }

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
