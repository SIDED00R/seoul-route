package otp

import (
	"math"

	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
)

// trimStationWalk 는 역 안에서 끝나거나 시작하는 도보 구간을 출입구에서 자른다. 출입구 단계(ENTER_STATION·EXIT_STATION)
// 중 마지막이 ENTER_STATION 이면 역으로 들어가는 구간이라 그 출입구에서 끝나고(도착 이름 = 출입구 이름), 첫째가
// EXIT_STATION 이면 역에서 나오는 구간이라 그 출입구에서 시작한다. 역을 지나가기만 하는 도보(들어갔다 나옴)는 두
// 조건에 걸리지 않아 그대로다. 출입구와 승강장 사이 역 안 통로는 경로선·steps 에서 빼고, 거리(Distance)·시각(Start·End)·
// 소요는 OTP 값 그대로 둔다. 앱 안내는 구간 끝점 반경으로 다음 구간으로 넘기므로 출입구에 닿으면 대중교통 구간으로 넘어간다.
func trimStationWalk(leg *Leg) {
	if leg.Mode != "WALK" || len(leg.Steps) == 0 {
		return
	}
	enter, exit := stationGates(leg.Steps)
	if enter < 0 && exit < 0 {
		return
	}
	from, to := 0, len(leg.Steps)-1
	if exit >= 0 {
		from = exit
	}
	if enter >= 0 {
		to = enter
	}
	trimPolyline(leg, enter, exit)
	leg.Steps = append([]Step(nil), leg.Steps[from:to+1]...)
	if exit >= 0 {
		step := leg.Steps[0]
		leg.FromLatitude, leg.FromLongitude = step.Latitude, step.Longitude
		if step.Entrance != "" {
			leg.FromName = step.Entrance
		}
	}
	if enter >= 0 {
		step := leg.Steps[len(leg.Steps)-1]
		leg.ToLatitude, leg.ToLongitude = step.Latitude, step.Longitude
		if step.Entrance != "" {
			leg.ToName = step.Entrance
		}
	}
}

// trimPolyline 은 경로선을 출입구 단계(enter·exit, 없으면 -1)에 가장 가까운 점 사이로 자른다.
func trimPolyline(leg *Leg, enter, exit int) {
	points := crossing.DecodePolyline(leg.Polyline)
	low, high := 0, len(points)-1
	if exit >= 0 {
		low = nearestVertex(points, 0, leg.Steps[exit])
	}
	if enter >= 0 {
		high = nearestVertex(points, low, leg.Steps[enter])
	}
	if len(points) >= 2 && high > low {
		leg.Polyline = encodePolyline(points[low : high+1])
	}
}

// stationGates 는 역으로 들어가는 출입구 단계 번호(enter)와 역에서 나오는 출입구 단계 번호(exit)다. 없으면 -1.
func stationGates(steps []Step) (enter, exit int) {
	var gates []int // 출입구 단계 번호
	for i, step := range steps {
		if step.Direction == "ENTER_STATION" || step.Direction == "EXIT_STATION" {
			gates = append(gates, i)
		}
	}
	enter, exit = -1, -1
	if len(gates) == 0 {
		return enter, exit
	}
	if last := gates[len(gates)-1]; steps[last].Direction == "ENTER_STATION" {
		enter = last
	}
	if first := gates[0]; steps[first].Direction == "EXIT_STATION" {
		exit = first
	}
	return enter, exit
}

// nearestVertex 는 points[start:] 중 단계 지점에 가장 가까운 점의 번호.
func nearestVertex(points []crossing.Point, start int, step Step) int {
	best, bestSquaredMeters := start, math.Inf(1)
	for i := start; i < len(points); i++ {
		deltaLatitudeMeters := (points[i].Latitude - step.Latitude) * 111000
		deltaLongitudeMeters := (points[i].Longitude - step.Longitude) * 88000
		squaredMeters := deltaLatitudeMeters*deltaLatitudeMeters + deltaLongitudeMeters*deltaLongitudeMeters
		if squaredMeters < bestSquaredMeters {
			best, bestSquaredMeters = i, squaredMeters
		}
	}
	return best
}
