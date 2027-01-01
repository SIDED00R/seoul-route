package realtime

import (
	"strings"
	"time"
)

// 버스 "운행종료" 를 믿는 시각 범위(막차대, KST): lastBusFromHour 시 이후이거나 lastBusToHour 시 전.
// 심야버스를 뺀 버스의 정류장별 실제 막차 시각 분포에서 정했다. 버스 API 를 다시 받으면(gtfsgen fetch) 정류장별 lastTm 으로
// 다시 잰다.
const (
	lastBusFromHour = 12
	lastBusToHour   = 3
)

// TrustsBusEnded 는 노선 번호가 route 인 버스의 정류장 "운행종료" 를 at 시각에 그대로 믿을지다. 첫차 전에도 "운행종료" 로 오므로
// 막차대에만 믿는다. 심야버스(노선 번호가 N 으로 시작)는 첫 출발이 막차대 안이라 믿지 않는다.
func TrustsBusEnded(route string, at time.Time) bool {
	hour := at.In(kst).Hour()
	return (hour >= lastBusFromHour || hour < lastBusToHour) && !strings.HasPrefix(route, "N")
}
