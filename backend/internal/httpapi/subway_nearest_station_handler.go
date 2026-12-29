package httpapi

import (
	"math"
	"net/http"
	"strconv"

	"github.com/SIDED00R/seoul-route/backend/internal/route"
	"github.com/SIDED00R/seoul-route/backend/internal/stationdepth"
)

// nearestStation 은 좌표에서 가까운 역이다. 좌표는 그 역에서 물은 곳과 가장 가까운 자리(승강장이나 역 좌표)다. UnknownUnderground
// 와 UnknownSurface 는 PlatformDepthsMeters 에 없는 지하 승강장과 지상 승강장이 더 있다는 뜻이다.
type nearestStation struct {
	Name                 string    `json:"name"`
	Latitude             float64   `json:"latitude"`
	Longitude            float64   `json:"longitude"`
	PlatformDepthsMeters []float64 `json:"platform_depths_meters"`
	UnknownUnderground   bool      `json:"unknown_underground"`
	UnknownSurface       bool      `json:"unknown_surface"`
	// AllDepthsKnown 은 위 두 값이 생기기 전에 설치된 앱이 읽는다.
	AllDepthsKnown bool `json:"all_depths_known"`
}

// handleSubwayNearestStation 은 좌표에서 가장 가까운 역과 승강장 깊이를 돌려준다. 열차 안 출발지(on_board)로 경로를 찾을 때 고르는
// 역과 같고, 그 거리 안에 역이 없으면 station 이 null 이다. 좌표는 쿼리로 받으므로 접근 로그에 남지 않는다.
func (s *Server) handleSubwayNearestStation(w http.ResponseWriter, r *http.Request) {
	latitude, errLatitude := strconv.ParseFloat(r.URL.Query().Get("latitude"), 64)
	longitude, errLongitude := strconv.ParseFloat(r.URL.Query().Get("longitude"), 64)
	// NaN 은 어떤 비교에도 false 라 범위 검사를 그냥 지나간다(무한대는 범위 검사에 걸린다).
	if errLatitude != nil || errLongitude != nil || math.IsNaN(latitude) || math.IsNaN(longitude) ||
		latitude < route.MinLatitude || latitude > route.MaxLatitude ||
		longitude < route.MinLongitude || longitude > route.MaxLongitude {
		writeError(w, http.StatusBadRequest, "서울·경기·인천 안의 latitude·longitude 가 필요하다")
		return
	}
	station, position, ok := s.Planner.NearestStation(latitude, longitude)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"station": nil})
		return
	}
	depths := stationdepth.Of(station.Name)
	meters := depths.Meters
	if meters == nil {
		meters = []float64{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"station": nearestStation{
		Name: station.Name, Latitude: position.Latitude, Longitude: position.Longitude,
		PlatformDepthsMeters: meters,
		UnknownUnderground:   depths.UnknownUnderground,
		UnknownSurface:       depths.UnknownSurface,
		AllDepthsKnown:       !depths.UnknownUnderground && !depths.UnknownSurface,
	}})
}
