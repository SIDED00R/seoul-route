package build

import (
	"strconv"
	"strings"
)

// 버스 구간 주행속도 상한(이슈 #193). 노선 API 의 구간 평균속도(sectSpd)는 9월 캐시(2026-09-12 받음)에서 0 아닌 구간
// 87,230개 중 시속 60km 초과가 7,843개(간선·지선 8~9%)이고 최대 198km/h 였다(142번 한남오거리→신사역 2,434m 133km/h).
// 서울 시내버스(마을·간선·지선·순환)는 도심 제한속도가 대부분 50~60km/h 라 MaxCitySectSpeedKmh, 고속도로를 타는 광역·공항·
// 경기·인천 버스는 MaxExpressSectSpeedKmh 로 자른다. 캐시를 새로 받으면 분포를 다시 보고, 버스 위치 표본으로 재보정한다.
const (
	MaxCitySectSpeedKmh    = 60.0
	MaxExpressSectSpeedKmh = 80.0
)

// busSectionKmh 는 구간 주행시간 계산에 쓸 속도(km/h)를 돌려준다. sectSpd 가 비었거나 MinSectSpeedKmh 미만이면
// FallbackSpeedKmh(slow 는 0 이 아닌 값이 MinSectSpeedKmh 미만이었을 때 참), 노선 종류별 상한을 넘으면 상한(capped 참).
func busSectionKmh(sectSpd, routeType string) (kmh float64, slow, capped bool) {
	spd, _ := strconv.Atoi(strings.TrimSpace(sectSpd))
	kmh = float64(spd)
	if kmh < MinSectSpeedKmh {
		return FallbackSpeedKmh, kmh > 0, false
	}
	limit := MaxExpressSectSpeedKmh
	switch strings.TrimSpace(routeType) {
	case "2", "3", "4", "5": // 마을·간선·지선·순환
		limit = MaxCitySectSpeedKmh
	}
	if kmh > limit {
		return limit, false, true
	}
	return kmh, false, false
}
