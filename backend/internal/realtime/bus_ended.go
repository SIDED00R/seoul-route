package realtime

import (
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 버스 "운행종료" 로 후보를 빼는 탑승 예정 시각 범위(막차대, KST): lastBusFromHour 시 이후이거나 lastBusToHour 시 전.
// 심야버스를 뺀 버스의 정류장별 실제 막차 시각 분포에서 정했다. 버스 API 를 다시 받으면(gtfsgen fetch) 정류장별 lastTm 으로
// 다시 잰다.
const (
	lastBusFromHour = 12
	lastBusToHour   = 3
)

// shouldDropEndedBus 는 첫 탑승 버스 leg 가 scheduled 에 탈 예정일 때 그 정류장의 "운행종료" 로 후보를 빼는지. 심야버스(노선
// 번호가 N 으로 시작)는 첫 출발이 막차대 안이라 빼지 않는다.
func shouldDropEndedBus(leg otp.Leg, scheduled time.Time) bool {
	hour := scheduled.Hour()
	return (hour >= lastBusFromHour || hour < lastBusToHour) && !strings.HasPrefix(leg.Route, "N")
}
