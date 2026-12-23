package otp

import (
	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// AboveGround 는 leg 가 건너는 횡단 중 역 지하를 통과하는 동안(ENTER_STATION 부터 다음 EXIT_STATION 까지)의 것을 뺀다.
func (l Leg) AboveGround(crossings []crossing.Crossing) []crossing.Crossing {
	if len(crossings) == 0 {
		return nil
	}
	starts := l.stepStarts()
	var kept []crossing.Crossing
	for _, candidate := range crossings {
		underground := false
		for i, step := range l.Steps {
			if starts[i] > candidate.StartMeters {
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
// 모르는 앱은 나누기 전과 같은 직진으로 안내한다.
func (l *Leg) AddCrosswalkSteps(crossings []crossing.Crossing) {
	if l.Mode != "WALK" || len(crossings) == 0 || len(l.Steps) == 0 {
		return
	}
	starts := l.stepStarts()
	var steps []Step
	next := 0 // 아직 넣지 않은 첫 횡단
	for i, step := range l.Steps {
		piece, walked := step, 0.0
		for ; next < len(crossings) && crossings[next].StartMeters < starts[i+1]; next++ {
			at := step.DistanceMeters * (crossings[next].StartMeters - starts[i]) / (starts[i+1] - starts[i])
			piece.DistanceMeters = at - walked
			steps = append(steps, piece)
			piece = Step{Direction: "CONTINUE", AbsoluteDirection: step.AbsoluteDirection, Street: step.Street,
				Latitude: crossings[next].Start.Latitude, Longitude: crossings[next].Start.Longitude, Crosswalk: true}
			walked = at
		}
		piece.DistanceMeters = step.DistanceMeters - walked
		steps = append(steps, piece)
	}
	l.Steps = steps
}

// stepStarts 는 단계마다 경로선 시작부터 그 단계 시작점까지의 거리(m)이고, 마지막에 경로선 전체 길이를 붙인다.
func (l Leg) stepStarts() []float64 {
	points := geo.DecodePolyline(l.Polyline)
	walked := make([]float64, len(points))
	for i := 1; i < len(points); i++ {
		walked[i] = walked[i-1] + geo.DistanceMeters(points[i-1].Latitude, points[i-1].Longitude,
			points[i].Latitude, points[i].Longitude)
	}
	starts := make([]float64, len(l.Steps)+1)
	vertex := 0
	for i := 1; i < len(l.Steps); i++ {
		vertex = nearestVertex(points, vertex, l.Steps[i])
		starts[i] = walked[vertex]
	}
	if len(points) > 0 {
		starts[len(l.Steps)] = walked[len(points)-1]
	}
	return starts
}
