package httpapi

import (
	"net/http"
	"sort"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
)

// busArrival 은 정류장에 올 버스 하나다.
type busArrival struct {
	Seconds int `json:"seconds"` // 지금부터 도착까지. 캐시에 있는 동안 예정 시각이 지난 차는 음수다
}

// handleBusArrivals 는 정류장에서 기다리는 동안 보여 줄 다음 버스를 이른 순으로 돌려준다. route_id·stop_id·route 는 경로 응답
// leg 의 route_id·from_stop_id·route(노선 번호)다. 실시간 값이 없는 노선이면 arrivals 가 비고, 서울 버스 API 가 운행종료로
// 알렸고 그 값을 믿을 수 있으면(TrustsBusEnded) ended 가 참이다.
func (s *Server) handleBusArrivals(w http.ResponseWriter, r *http.Request) {
	if s.Bus == nil {
		writeError(w, http.StatusServiceUnavailable, "버스 실시간 미설정")
		return
	}
	query := r.URL.Query()
	routeID, stopID := query.Get("route_id"), query.Get("stop_id")
	if routeID == "" || stopID == "" {
		writeError(w, http.StatusBadRequest, "route_id·stop_id 가 필요하다")
		return
	}
	found, _, err := s.Bus.FetchArrivalByGTFSID(r.Context(), routeID, stopID)
	if err != nil {
		s.Log.Warn("bus arrivals", "err", err)
		writeError(w, http.StatusBadGateway, "버스 도착정보 조회 실패")
		return
	}
	arrivals := []busArrival{}
	for _, seconds := range found.ExpectedSeconds {
		arrivals = append(arrivals, busArrival{Seconds: seconds})
	}
	sort.Slice(arrivals, func(i, j int) bool { return arrivals[i].Seconds < arrivals[j].Seconds })
	ended := found.Ended && realtime.TrustsBusEnded(query.Get("route"), time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"arrivals": arrivals, "ended": ended})
}
