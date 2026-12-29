package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// maxTrackPoints 는 한 번에 묻는 점의 상한이다. 앱은 최근 1분의 위치를 보내고, 위치는 1초에 한 번까지 온다.
const maxTrackPoints = 120

// handleSubwaySurfaceTrack 은 모든 점이 도시철도의 지상 선로 위인지 돌려준다. 앱이 버스나 도보로 안내하던 중에 지상 열차를 탔는지
// 판정할 때 쓴다.
func (s *Server) handleSubwaySurfaceTrack(w http.ResponseWriter, r *http.Request) {
	if s.SurfaceTracks == nil {
		writeError(w, http.StatusServiceUnavailable, "지상 선로 자료 없음")
		return
	}
	var body struct {
		Points []struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"points"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil ||
		len(body.Points) == 0 || len(body.Points) > maxTrackPoints {
		writeError(w, http.StatusBadRequest, "points 가 1~120개 필요하다")
		return
	}
	points := make([]geo.Point, 0, len(body.Points))
	for _, point := range body.Points {
		points = append(points, geo.Point{Latitude: point.Latitude, Longitude: point.Longitude})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"on_track": s.SurfaceTracks.CoversAll(points)})
}
