package route

import "time"

// 경유지 체류(Point.StayMinutes) 규칙은 docs/via-stay-bike-limit.md 에 있다.

// maxStayMinutes 는 경유지 하나의 체류 입력 상한(분). 앱은 안내 시작 후 6시간 안의 진행 중 안내만 되살린다
// (app/lib/guide/guide_store.dart).
const maxStayMinutes = 180

func hasStay(vias []Point) bool {
	for _, via := range vias {
		if via.StayMinutes > 0 {
			return true
		}
	}
	return false
}

func stayOf(via Point) time.Duration { return time.Duration(via.StayMinutes) * time.Minute }
