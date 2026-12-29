package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
	"github.com/SIDED00R/seoul-route/backend/internal/stationdepth"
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
	arrivals, err := s.ArrivalBoard.FindNext(r.Context(), line, station, next, to)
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

// handleSubwayGroundPressure 는 좌표에서 가까운 지하철역 지상의 지금 기압을 돌려준다. 근처에 높이를 아는 역이 없으면
// pressure_hpa 가 null 이다. 좌표는 쿼리로 받으므로 접근 로그에 남지 않는다.
func (s *Server) handleSubwayGroundPressure(w http.ResponseWriter, r *http.Request) {
	latitude, longitude, ok := readServiceAreaPoint(w, r)
	if !ok {
		return
	}
	hpa, ok, err := s.GroundPressure.EstimateAt(r.Context(), latitude, longitude)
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
	latitude, longitude, ok := readServiceAreaPoint(w, r)
	if !ok {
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
