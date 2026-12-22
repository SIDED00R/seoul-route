package build

import (
	"strconv"
	"strings"
)

// fallbackSpeedKilometersPerHour: 구간속도(sectSpd)를 못 쓸 때의 속도. 위치 표본으로 정한 초기값이며 시간대별 표본으로 재보정한다.
// minSectionSpeedKilometersPerHour: 구간속도가 이 값 미만이면 결측으로 본다. 캐시의 구간속도와 정류장별 첫차 시각을 대조해
// 정한 값이라 캐시를 새로 받으면 다시 잰다.
const (
	fallbackSpeedKilometersPerHour   = 18.0
	minSectionSpeedKilometersPerHour = 5.0
)

// 버스 구간 주행속도 상한. 노선 API 의 구간 평균속도(sectSpd)에는 시내 구간인데 시속 60km 를 넘는 값이 섞여 있다(실측).
// 60km/h 는 도심 제한속도(대부분 50~60km/h)의 위쪽 값, 80km/h 는 서울 도시고속도로(올림픽대로·강변북로) 제한속도다.
// 빌드 보고서의 상한 구간 수가 크게 달라지면 분포를 다시 보고, 버스 위치 표본이 모이면 재보정한다.
const (
	maxCitySectionSpeedKilometersPerHour    = 60.0
	maxExpressSectionSpeedKilometersPerHour = 80.0
)

// busSectionSpeedKilometersPerHour 는 구간 주행시간 계산에 쓸 속도(km/h)를 돌려준다. slow 는 0 이 아닌 구간속도가 결측으로
// 처리돼 폴백 속도를 썼을 때, capped 는 노선 종류별 상한을 넘어 상한을 썼을 때 참이다.
func busSectionSpeedKilometersPerHour(sectionSpeed, routeType string) (kilometersPerHour float64, slow, capped bool) {
	speed, _ := strconv.Atoi(strings.TrimSpace(sectionSpeed))
	kilometersPerHour = float64(speed)
	if kilometersPerHour < minSectionSpeedKilometersPerHour {
		return fallbackSpeedKilometersPerHour, kilometersPerHour > 0, false
	}
	limit := maxCitySectionSpeedKilometersPerHour
	switch strings.TrimSpace(routeType) {
	case "1", "6", "7", "8": // 공항·광역·인천·경기. 고속도로를 탄다
		limit = maxExpressSectionSpeedKilometersPerHour
	}
	if kilometersPerHour > limit {
		return limit, false, true
	}
	return kilometersPerHour, false, false
}
