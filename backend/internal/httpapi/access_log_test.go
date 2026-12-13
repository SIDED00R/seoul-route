package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

// 타일 경로의 좌표는 위치 정보라 접근 로그에는 라우트 패턴만 남는다.
func TestLogRequests(t *testing.T) {
	s, pool := testServer(t)
	var logs bytes.Buffer
	s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	h := s.Router()
	token, _ := login(t, h, pool, "")

	t.Run("tile_request_logs_route_pattern_without_coordinates", func(t *testing.T) {
		do(t, h, http.MethodGet, "/tiles/17/111772/50786.png", "", token)
		if got := logs.String(); strings.Contains(got, "111772") || !strings.Contains(got, "path=/tiles/{z}/{x}/{y}.png") {
			t.Fatalf("로그=%s, want 타일 라우트 패턴만", got)
		}
	})
}
