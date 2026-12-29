package httpapi

import (
	"math"
	"net/http"
	"strconv"

	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

// handleSubwayGroundPressure 는 좌표에서 가까운 지하철역 지상의 지금 기압을 돌려준다. 근처에 높이를 아는 역이 없으면
// pressure_hpa 가 null 이다. 좌표는 쿼리로 받으므로 접근 로그에 남지 않는다.
func (s *Server) handleSubwayGroundPressure(w http.ResponseWriter, r *http.Request) {
	latitude, errLatitude := strconv.ParseFloat(r.URL.Query().Get("latitude"), 64)
	longitude, errLongitude := strconv.ParseFloat(r.URL.Query().Get("longitude"), 64)
	// NaN 은 어떤 비교에도 false 라 범위 검사를 그냥 지나간다(무한대는 범위 검사에 걸린다).
	if errLatitude != nil || errLongitude != nil || math.IsNaN(latitude) || math.IsNaN(longitude) ||
		latitude < route.MinLatitude || latitude > route.MaxLatitude ||
		longitude < route.MinLongitude || longitude > route.MaxLongitude {
		writeError(w, http.StatusBadRequest, "서울·경기·인천 안의 latitude·longitude 가 필요하다")
		return
	}
	hpa, ok, err := s.GroundPressure.At(r.Context(), latitude, longitude)
	if err != nil {
		s.Log.Warn("ground pressure", "err", err)
		writeError(w, http.StatusBadGateway, "날씨 기압 조회 실패")
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"pressure_hpa": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pressure_hpa": hpa})
}
