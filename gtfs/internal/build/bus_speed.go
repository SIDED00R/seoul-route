package build

import (
	"strconv"
	"strings"
)

// 폴백 속도는 위치 표본으로 정한 초기값이며 시간대별 표본으로 재보정한다.
// MinSectionSpeedKilometersPerHour: 구간속도(sectSpd)가 이 값 미만이면 결측으로 보고 FallbackSpeedKilometersPerHour 를
// 쓴다. 출처: fetch 캐시의 구간속도와 정류장별 첫차 시각 대조. 캐시를 새로 받으면 다시 잰다.
const (
	FallbackSpeedKilometersPerHour   = 18.0
	MinSectionSpeedKilometersPerHour = 5.0
)

// 버스 구간 주행속도 상한(이슈 #193). 노선 API 의 구간 평균속도(sectSpd)에는 시내 구간인데 시속 60km 를 넘는 값이
// 섞여 있다(실측). 고속도로를 타는 공항·광역·인천·경기 버스(routeType 1·6·7·8)는
// MaxExpressSectionSpeedKilometersPerHour(서울 도시고속도로 올림픽대로·강변북로 제한속도 80km/h), 그 밖의
// 시내버스(마을·간선·지선·순환·심야·관광·종류 모름)는 MaxCitySectionSpeedKilometersPerHour(도심 제한속도 대부분
// 50~60km/h)로 자른다. 빌드 보고서의 상한 구간 수가 크게 달라지면 분포를 다시 보고, 버스 위치 표본이 모이면 재보정한다.
const (
	MaxCitySectionSpeedKilometersPerHour    = 60.0
	MaxExpressSectionSpeedKilometersPerHour = 80.0
)

// busSectionSpeedKilometersPerHour 는 구간 주행시간 계산에 쓸 속도(km/h)를 돌려준다. sectSpd 가 비었거나
// MinSectionSpeedKilometersPerHour 미만이면 FallbackSpeedKilometersPerHour(slow 는 0 이 아닌 값이
// MinSectionSpeedKilometersPerHour 미만이었을 때 참), 노선 종류별 상한을 넘으면 상한(capped 참).
func busSectionSpeedKilometersPerHour(sectionSpeed, routeType string) (kilometersPerHour float64, slow, capped bool) {
	speed, _ := strconv.Atoi(strings.TrimSpace(sectionSpeed))
	kilometersPerHour = float64(speed)
	if kilometersPerHour < MinSectionSpeedKilometersPerHour {
		return FallbackSpeedKilometersPerHour, kilometersPerHour > 0, false
	}
	limit := MaxCitySectionSpeedKilometersPerHour
	switch strings.TrimSpace(routeType) {
	case "1", "6", "7", "8": // 공항·광역·인천·경기
		limit = MaxExpressSectionSpeedKilometersPerHour
	}
	if kilometersPerHour > limit {
		return limit, false, true
	}
	return kilometersPerHour, false, false
}
