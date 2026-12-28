package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

// recentRoutesKept: 사용자마다 남기는 최근 경로 수.
const recentRoutesKept = 20

// recentRoute 는 목록 한 줄. Request 는 저장한 출발지, 도착지, 경유지(체류 포함), 구간 수단이다. 시각, 따릉이 한도, 건물 안에서
// 걸리는 시간은 없다.
type recentRoute struct {
	Request    json.RawMessage `json:"request"`
	SearchedAt string          `json:"searched_at"`
}

// handleGetRecentRoutes 는 최근 검색을 새 것부터 돌려준다.
func (s *Server) handleGetRecentRoutes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(),
		`SELECT request, searched_at FROM recent_routes WHERE user_id = $1 ORDER BY searched_at DESC LIMIT $2`,
		userIDFrom(r.Context()), recentRoutesKept)
	if err != nil {
		s.Log.Error("recent routes query", "err", err)
		writeError(w, http.StatusInternalServerError, "최근 경로 조회 실패")
		return
	}
	defer rows.Close()
	out := []recentRoute{}
	for rows.Next() {
		var request []byte
		var at time.Time
		if err := rows.Scan(&request, &at); err != nil {
			s.Log.Error("recent routes scan", "err", err)
			writeError(w, http.StatusInternalServerError, "최근 경로 조회 실패")
			return
		}
		out = append(out, recentRoute{Request: request, SearchedAt: at.Format(time.RFC3339)})
	}
	if err := rows.Err(); err != nil {
		s.Log.Error("recent routes rows", "err", err)
		writeError(w, http.StatusInternalServerError, "최근 경로 조회 실패")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routes": out})
}

// handleDeleteRecentRoutes 는 최근 경로를 전부 지운다. 어디를 다녔는지 남기고 싶지 않을 때 쓴다.
func (s *Server) handleDeleteRecentRoutes(w http.ResponseWriter, r *http.Request) {
	const deleteQuery = `DELETE FROM recent_routes WHERE user_id = $1`
	if _, err := s.DB.Exec(r.Context(), deleteQuery, userIDFrom(r.Context())); err != nil {
		s.Log.Error("recent routes delete", "err", err)
		writeError(w, http.StatusInternalServerError, "최근 경로 삭제 실패")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSaveRecentRoute 는 앱이 열어 본 경로의 검색 조건(/routes/plan 과 같은 본문)을 기록한다.
func (s *Server) handleSaveRecentRoute(w http.ResponseWriter, r *http.Request) {
	var request route.PlanRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "요청 본문 오류")
		return
	}
	if err := route.Validate(request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.saveRecentRoute(r.Context(), userIDFrom(r.Context()), request); err != nil {
		s.Log.Error("recent route save", "err", err)
		writeError(w, http.StatusInternalServerError, "최근 경로 저장 실패")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveRecentRoute 는 검색 조건을 기록한다. 같은 조건이면 그 줄을 이번 요청으로 덮어쓰고, 오래된 것은 지운다.
func (s *Server) saveRecentRoute(ctx context.Context, userID string, request route.PlanRequest) error {
	request.Origin.BuildingSeconds, request.Destination.BuildingSeconds = 0, 0
	for i := range request.Via {
		request.Via[i].BuildingSeconds = 0
	}
	body, err := json.Marshal(map[string]any{
		"origin": request.Origin, "destination": request.Destination, "via": request.Via, "segment_modes": request.Modes,
	})
	if err != nil {
		return err
	}
	// 사용자 행을 잠가 탈퇴(handleDeleteMe 도 같은 행을 먼저 잠근다)와 순서를 정하고, 살아 있을 때만 넣는다.
	transaction, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var alive string
	switch err := transaction.QueryRow(ctx,
		`SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, userID).Scan(&alive); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil // 탈퇴한 사용자 — 기록을 남기지 않는다
	case err != nil:
		return err
	}
	if _, err := transaction.Exec(ctx, `
		INSERT INTO recent_routes(user_id, dedup_key, request, searched_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (user_id, dedup_key) DO UPDATE SET request = EXCLUDED.request, searched_at = now()`,
		userID, recentRouteKey(request), body); err != nil {
		return err
	}
	if err := trimRecentRoutes(ctx, transaction, userID); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// trimRecentRoutes 는 최근 recentRoutesKept 개만 남기고 지운다.
func trimRecentRoutes(ctx context.Context, transaction pgx.Tx, userID string) error {
	_, err := transaction.Exec(ctx, `
		DELETE FROM recent_routes
		WHERE user_id = $1 AND dedup_key NOT IN (
			SELECT dedup_key FROM recent_routes WHERE user_id = $1 ORDER BY searched_at DESC LIMIT $2)`,
		userID, recentRoutesKept)
	return err
}

// recentRouteKey 는 같은 검색을 한 줄로 묶는 열쇠. 좌표는 소수 5자리(약 1m)로 줄여 손끝 차이로 줄이 늘지 않게 한다.
// 장소 이름은 넣지 않는다 — 같은 자리를 "현재 위치 · ○○빌딩" 과 검색 결과로 각각 고른 것을 따로 세지 않는다.
func recentRouteKey(request route.PlanRequest) string {
	var builder strings.Builder
	point := func(point route.Point) { fmt.Fprintf(&builder, "%.5f,%.5f>", point.Latitude, point.Longitude) }
	point(request.Origin)
	for _, value := range request.Via {
		point(value)
	}
	point(request.Destination)
	for _, mode := range request.Modes {
		builder.WriteString(string(mode))
		builder.WriteByte(',')
	}
	return builder.String()
}
