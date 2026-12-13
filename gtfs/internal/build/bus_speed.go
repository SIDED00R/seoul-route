package build

import (
	"strconv"
	"strings"
)

// 버스 구간 주행속도 상한(이슈 #193). 노선 API 의 구간 평균속도(sectSpd)는 9월 캐시(2026-09-12 받음)에서 0 아닌 구간
// 87,230개 중 시속 60km 초과가 7,843개(간선·지선 8~9%)이고 최대 198km/h 였다(142번 한남오거리→신사역 2,434m 133km/h).
// 고속도로를 타는 공항·광역·인천·경기 버스(routeType 1·6·7·8)는 MaxExpressSectionSpeedKMH(서울 도시고속도로
// 올림픽대로·강변북로 제한속도 80km/h), 그 밖의 시내버스(마을·간선·지선·순환·심야·관광·종류 모름)는
// MaxCitySectionSpeedKMH(도심 제한속도 대부분 50~60km/h)로 자른다. 빌드 보고서의 상한 구간 수(9월 캐시 4,308)가 크게 달라지면 분포를 다시 보고, 버스 위치
// 표본이 모이면 재보정한다.
const (
	MaxCitySectionSpeedKMH    = 60.0
	MaxExpressSectionSpeedKMH = 80.0
)

// busSectionKMH 는 구간 주행시간 계산에 쓸 속도(km/h)를 돌려준다. sectSpd 가 비었거나 MinSectionSpeedKMH 미만이면
// FallbackSpeedKMH(slow 는 0 이 아닌 값이 MinSectionSpeedKMH 미만이었을 때 참), 노선 종류별 상한을 넘으면
// 상한(capped 참).
func busSectionKMH(sectSpd, routeType string) (kmh float64, slow, capped bool) {
	spd, _ := strconv.Atoi(strings.TrimSpace(sectSpd))
	kmh = float64(spd)
	if kmh < MinSectionSpeedKMH {
		return FallbackSpeedKMH, kmh > 0, false
	}
	limit := MaxCitySectionSpeedKMH
	switch strings.TrimSpace(routeType) {
	case "1", "6", "7", "8": // 공항·광역·인천·경기
		limit = MaxExpressSectionSpeedKMH
	}
	if kmh > limit {
		return limit, false, true
	}
	return kmh, false, false
}
