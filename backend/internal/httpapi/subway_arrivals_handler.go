package httpapi

import (
	"net/http"

	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
)

// handleSubwayArrivals 는 승강장에서 기다리는 동안 보여 줄 다음 열차를 돌려준다. line·station·next(다음 정차역)·to(하차역)는
// 경로 응답 leg 의 route·from_name·next_stop·to_name 이다.
func (s *Server) handleSubwayArrivals(w http.ResponseWriter, r *http.Request) {
	if s.ArrivalBoard == nil {
		writeError(w, http.StatusServiceUnavailable, "지하철 실시간 미설정")
		return
	}
	query := r.URL.Query()
	line, station, next, to := query.Get("line"), query.Get("station"), query.Get("next"), query.Get("to")
	if line == "" || station == "" || next == "" || to == "" {
		writeError(w, http.StatusBadRequest, "line·station·next·to 가 필요하다")
		return
	}
	arrivals, err := s.ArrivalBoard.Next(r.Context(), line, station, next, to)
	if err != nil {
		s.Log.Warn("subway arrivals", "err", err)
		writeError(w, http.StatusBadGateway, "지하철 도착정보 조회 실패")
		return
	}
	if arrivals == nil {
		arrivals = []realtime.Arrival{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"arrivals": arrivals})
}
