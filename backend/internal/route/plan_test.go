package route

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

var (
	seoul   = Point{Latitude: 37.5547, Longitude: 126.9707}
	yeouido = Point{Latitude: 37.5216, Longitude: 126.9243}
	gangnam = Point{Latitude: 37.4979, Longitude: 127.0276}
)

// fakeOTP 는 요청마다 answer 가 정한 itinerary 를 돌려준다. 탐색 변형·구간을 여러 goroutine 에서 부르므로 잠근다.
type fakeOTP struct {
	mutex  sync.Mutex
	answer func(otp.Request) ([]otp.Itinerary, error)
}

func (f *fakeOTP) Plan(_ context.Context, request otp.Request) ([]otp.Itinerary, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return f.answer(request)
}

// itineraryBetween 은 start~end 여정이다. Duration 은 두 시각의 차다.
func itineraryBetween(start, end string, legs ...otp.Leg) otp.Itinerary {
	startTime, _ := time.Parse(time.RFC3339, start)
	endTime, _ := time.Parse(time.RFC3339, end)
	return otp.Itinerary{Start: start, End: end, DurationSeconds: endTime.Sub(startTime).Seconds(), Legs: legs}
}

// walkingOTP 는 모든 요청에 14:00~14:30 도보 여정 하나를 돌려준다.
func walkingOTP() *fakeOTP {
	return &fakeOTP{answer: func(otp.Request) ([]otp.Itinerary, error) {
		return []otp.Itinerary{itineraryBetween("2026-09-14T14:00:00+09:00", "2026-09-14T14:30:00+09:00",
			otp.Leg{Mode: "WALK"})}, nil
	}}
}

// 학습값은 이동 중 평균이고 OTP 의 속도는 평지 최대속도라, OTP 에 넣는 값은 학습값보다 크다. 방향이 뒤집혀도 ETA 가
// 그럴듯하게 틀릴 뿐 오류는 나지 않는다.
func TestOTPSpeed(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		convert func(float64) float64
		average float64
		want    float64
	}{
		{"walk_average_scaled_up_to_otp_speed", WalkOTPSpeed, 1.2, 1.2333},
		{"bike_average_scaled_up_to_otp_speed", BikeOTPSpeed, 3.5, 3.9326},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := testCase.convert(testCase.average); math.Abs(got-testCase.want) > 0.0001 {
				t.Errorf("convert(%v) = %v, want %v", testCase.average, got, testCase.want)
			}
		})
	}
}
