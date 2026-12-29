package otp

import (
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// mergedTurnMeters 는 OTP 가 같은 쪽으로 꺾는 두 회전을 유턴 하나로 합치는 거리(m)다.
const mergedTurnMeters = 30.0

// AboveGround 는 leg 가 건너는 횡단 중 역 지하를 통과하는 동안(ENTER_STATION 부터 다음 EXIT_STATION 까지)의 것을 뺀다.
func (l Leg) AboveGround(crossings []crossing.Crossing) []crossing.Crossing {
	if len(crossings) == 0 {
		return nil
	}
	startMeters := l.stepStartMeters()
	var kept []crossing.Crossing
	for _, candidate := range crossings {
		underground := false
		for i, step := range l.Steps {
			if startMeters[i] > candidate.StartMeters {
				break
			}
			switch step.Direction {
			case "ENTER_STATION":
				underground = true
			case "EXIT_STATION":
				underground = false
			}
		}
		if !underground {
			kept = append(kept, candidate)
		}
	}
	return kept
}

// AddCrosswalkSteps 는 도보 leg 의 안내 단계를 횡단보도에서 나눈다. 넣는 단계의 Direction 은 CONTINUE 라, Crosswalk 를
// 모르는 앱은 나누기 전과 같은 직진으로 안내한다. 횡단보도 바로 뒤의 유턴은 그쪽 회전으로 바꾼다. 유턴에 합쳐진 두 회전 중
// 앞의 것을 횡단보도 단계가 대신하고, 그대로 두면 되돌아 건너라는 말로 들린다.
func (l *Leg) AddCrosswalkSteps(crossings []crossing.Crossing) {
	if l.Mode != "WALK" || len(crossings) == 0 || len(l.Steps) == 0 {
		return
	}
	startMeters := l.stepStartMeters()
	var steps []Step
	next := 0 // 아직 넣지 않은 첫 횡단
	for i, step := range l.Steps {
		if last := len(steps) - 1; last >= 0 && steps[last].Crosswalk && steps[last].DistanceMeters < mergedTurnMeters {
			step.Direction = strings.TrimPrefix(step.Direction, "UTURN_")
		}
		piece, walkedMeters := step, 0.0
		for ; next < len(crossings) && crossings[next].StartMeters < startMeters[i+1]; next++ {
			offsetMeters := step.DistanceMeters * (crossings[next].StartMeters - startMeters[i]) /
				(startMeters[i+1] - startMeters[i])
			piece.DistanceMeters = offsetMeters - walkedMeters
			steps = append(steps, piece)
			piece = Step{Direction: "CONTINUE", AbsoluteDirection: step.AbsoluteDirection, Street: step.Street,
				Latitude: crossings[next].Start.Latitude, Longitude: crossings[next].Start.Longitude, Crosswalk: true}
			walkedMeters = offsetMeters
		}
		piece.DistanceMeters = step.DistanceMeters - walkedMeters
		steps = append(steps, piece)
	}
	l.Steps = steps
}

// stepStartMeters 는 단계마다 경로선 시작부터 그 단계 시작점까지의 거리이고, 마지막에 경로선 전체 길이를 붙인다.
func (l Leg) stepStartMeters() []float64 {
	points := geo.DecodePolyline(l.Polyline)
	walkedMeters := make([]float64, len(points))
	for i := 1; i < len(points); i++ {
		walkedMeters[i] = walkedMeters[i-1] + geo.DistanceMeters(points[i-1].Latitude, points[i-1].Longitude,
			points[i].Latitude, points[i].Longitude)
	}
	startMeters := make([]float64, len(l.Steps)+1)
	vertex := 0
	for i := 1; i < len(l.Steps); i++ {
		vertex = nearestVertex(points, vertex, l.Steps[i])
		startMeters[i] = walkedMeters[vertex]
	}
	if len(points) > 0 {
		startMeters[len(l.Steps)] = walkedMeters[len(points)-1]
	}
	return startMeters
}
