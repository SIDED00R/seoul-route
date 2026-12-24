// Package speed 는 안내 궤적에서 사용자별 걷기·자전거 속도를 학습한다.
// trip 하나의 샘플 → 수단별 이동 중 중앙값(TripSpeeds) → 사용자 프로파일로 수축(Apply).
package speed

import (
	"sort"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// 정확한 연속 위치 표본만 사용하고, 수단별 이동 속도 범위를 벗어난 쌍은 제외한다.
// 초기값이고 실기기 궤적이 쌓이면 재보정한다. 정확도 30m 는 건물 반사로 튀는 표본을, 최대 속도는 GPS 점프를, 최소 속도는
// 정지를 거른다. minPairCount 는 5초 간격 표본 1분치다.
const (
	maxAccuracyMeters = 30.0
	minPairSeconds    = 2.0
	maxPairSeconds    = 30.0
	minPairCount      = 12
)

var (
	MaxSpeedMetersPerSecond       = map[string]float64{"walk": 3.0, "bicycle": 12.0}
	minMovingSpeedMetersPerSecond = map[string]float64{"walk": 0.3, "bicycle": 0.5}
	// 활동 인식이 줄 수 있는 판정. 빈 값은 판정 정보가 없음을 뜻한다.
	Activities = map[string]bool{"walk": true, "bicycle": true, "vehicle": true, "still": true, "unknown": true}
)

type Sample struct {
	Timestamp           time.Time
	Latitude, Longitude float64
	AccuracyMeters      float64
	Mode                string // walk / bicycle / transit — 안내 구간의 수단
	Activity            string // 폰 활동 인식 판정 walk / bicycle / vehicle / still / unknown, 없으면 ""
}

// mismatch 는 활동 인식 판정이 안내 구간 수단과 다른 샘플인지. 정지(still)·미상(unknown)도 다른 것으로 본다 —
// 걷는 중으로 기록된 표본만 걷기 속도가 된다. 활동 인식이 없는 표본(빈 값)은 판단하지 않고 그대로 쓴다.
func (s Sample) mismatch() bool { return s.Activity != "" && s.Activity != s.Mode }

// Estimate 는 한 trip 한 수단의 결과. PairCount 는 이동 중으로 센 연속 쌍 수, OK 는 그 수가 minPairCount 이상인지,
// MismatchCount 는 활동 불일치로 뺀 쌍 수.
type Estimate struct {
	SpeedMetersPerSecond float64
	PairCount            int
	MismatchCount        int
	OK                   bool
}

// TripSpeeds 는 시각순 샘플에서 walk·bicycle 각각의 이동 중 중앙값 속도를 낸다. transit 샘플은 쓰지 않는다.
// 연속 쌍은 같은 수단이고 정확도가 좋고 간격이 2~30초일 때만 센다. 한쪽이라도 활동 불일치면 세지 않고
// MismatchCount 에 더한다.
func TripSpeeds(samples []Sample) map[string]Estimate {
	sort.Slice(samples, func(i, j int) bool { return samples[i].Timestamp.Before(samples[j].Timestamp) })
	speeds := map[string][]float64{}
	mismatch := map[string]int{}
	for i := 1; i < len(samples); i++ {
		first, second := samples[i-1], samples[i]
		maxSpeedMetersPerSecond, ok := MaxSpeedMetersPerSecond[second.Mode]
		if !ok || first.Mode != second.Mode || first.AccuracyMeters > maxAccuracyMeters ||
			second.AccuracyMeters > maxAccuracyMeters {
			continue
		}
		elapsedSeconds := second.Timestamp.Sub(first.Timestamp).Seconds()
		if elapsedSeconds < minPairSeconds || elapsedSeconds > maxPairSeconds {
			continue
		}
		if first.mismatch() || second.mismatch() {
			mismatch[second.Mode]++
			continue
		}
		speedMetersPerSecond := geo.DistanceMeters(first.Latitude, first.Longitude, second.Latitude, second.Longitude) /
			elapsedSeconds
		if speedMetersPerSecond < minMovingSpeedMetersPerSecond[second.Mode] ||
			speedMetersPerSecond > maxSpeedMetersPerSecond {
			continue
		}
		speeds[second.Mode] = append(speeds[second.Mode], speedMetersPerSecond)
	}
	out := map[string]Estimate{}
	for mode, values := range speeds {
		sort.Float64s(values)
		out[mode] = Estimate{SpeedMetersPerSecond: calculateMedian(values), PairCount: len(values),
			MismatchCount: mismatch[mode], OK: len(values) >= minPairCount}
	}
	for mode, count := range mismatch {
		if _, has := out[mode]; !has {
			out[mode] = Estimate{MismatchCount: count}
		}
	}
	return out
}

func calculateMedian(sorted []float64) float64 {
	count := len(sorted)
	if count%2 == 1 {
		return sorted[count/2]
	}
	return (sorted[count/2-1] + sorted[count/2]) / 2
}
