package otp

import (
	"math"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
)

// joinInterlined 는 같은 열차를 내리지 않고 이어 탄 구간 second(OTP interlineWithPreviousLeg — 생성 GTFS block_id,
// 2호선 성수·6호선 응암)를 앞 구간 first 에 붙인 한 구간을 돌려준다. 이어 탄 역(first 의 하차역, 정류장 jointID)은
// 중간 정차가 되고, 탑승 쪽 정보(출발역·행선지·다음 정차·앞뒤 차)는 first 의 것을 쓴다.
func joinInterlined(first, second Leg, jointID string) Leg {
	out := first
	out.ToName, out.ToLatitude, out.ToLongitude, out.End = second.ToName, second.ToLatitude, second.ToLongitude, second.End
	out.DistanceMeters += second.DistanceMeters
	out.DurationSeconds += second.DurationSeconds
	joint := Stop{Name: first.ToName, Latitude: first.ToLatitude, Longitude: first.ToLongitude, StopID: jointID}
	shift := 0 // second 출발의 first 출발 기준 초
	if start, err := time.Parse(time.RFC3339, first.Start); err == nil {
		if end, err := time.Parse(time.RFC3339, first.End); err == nil {
			joint.OffsetSeconds = int(end.Sub(start).Seconds())
		}
		if secondStart, err := time.Parse(time.RFC3339, second.Start); err == nil {
			shift = int(secondStart.Sub(start).Seconds())
		}
		if end, err := time.Parse(time.RFC3339, second.End); err == nil {
			out.DurationSeconds = end.Sub(start).Seconds()
		}
	}
	out.Stops = append(append([]Stop(nil), first.Stops...), joint)
	for _, stop := range second.Stops {
		stop.OffsetSeconds += shift
		out.Stops = append(out.Stops, stop)
	}
	out.Polyline = joinPolylines(first.Polyline, second.Polyline)
	return out
}

// joinPolylines 는 두 encoded polyline 을 이어 하나로 인코딩한다. secondLine 의 첫 점이 firstLine 의 끝점과 같으면 한 번만 넣는다.
func joinPolylines(firstLine, secondLine string) string {
	first, second := crossing.DecodePolyline(firstLine), crossing.DecodePolyline(secondLine)
	if len(first) > 0 && len(second) > 0 && first[len(first)-1] == second[0] {
		second = second[1:]
	}
	return encodePolyline(append(first, second...))
}

// encodePolyline 은 점 목록을 Google encoded polyline(정밀도 1e-5)으로 인코딩한다. crossing.DecodePolyline 의 역이다.
func encodePolyline(points []crossing.Point) string {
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
