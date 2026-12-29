package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestHandleTile(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")

	// 연결 오류(url.Error)에는 키가 든 상류 URL 이 실리므로 로그에는 실패 종류만 남는다.
	t.Run("unreachable_vworld_keeps_key_out_of_logs", func(t *testing.T) {
		checkTileUnreachableVWorldKeepsKeyOutOfLogs(t, base, token)
	})
	t.Run("truncated_tile_retried", func(t *testing.T) { checkTileTruncatedTileRetried(t, base, token) })
	t.Run("tile_response_with_renewed_token_is_private", func(t *testing.T) {
		checkTileResponseWithRenewedTokenIsPrivate(t, base, pool)
	})
}

func checkTileUnreachableVWorldKeepsKeyOutOfLogs(t *testing.T, base *Server, token string) {
	var logs bytes.Buffer
	server := freshServer(base)
	server.VWorldKey, server.VWorldBase = "SECRETKEY", "http://127.0.0.1:9"
	server.HTTP, server.Log = &http.Client{Timeout: 2 * time.Second}, slog.New(slog.NewTextHandler(&logs, nil))
	recorder, out := do(t, server.Router(), http.MethodGet, "/tiles/15/27944/12693.png", "", token)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("code=%d body=%v, want 502", recorder.Code, out)
	}
	if got := logs.String(); strings.Contains(got, "SECRETKEY") {
		t.Fatalf("로그에 키가 남았다: %s", got)
	}
}

func checkTileTruncatedTileRetried(t *testing.T, base *Server, token string) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Length", "8")
		if calls == 1 { // 8바이트를 보낸다고 하고 3바이트에서 끊는다
			w.Write([]byte("PNG"))
			return
		}
		w.Write([]byte("FULLTILE"))
	}))
	t.Cleanup(upstream.Close)
	server := freshServer(base)
	server.VWorldKey, server.VWorldBase = "KEY", upstream.URL
	recorder, _ := do(t, server.Router(), http.MethodGet, "/tiles/15/27944/12693.png", "", token)
	if body := recorder.Body.String(); recorder.Code != http.StatusOK || body != "FULLTILE" {
		t.Fatalf("code=%d body=%q, want 200 FULLTILE", recorder.Code, body)
	}
}

func checkTileResponseWithRenewedTokenIsPrivate(t *testing.T, base *Server, pool *pgxpool.Pool) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("PNG"))
	}))
	t.Cleanup(upstream.Close)
	server := freshServer(base)
	server.VWorldKey, server.VWorldBase = "KEY", upstream.URL
	_, userID := login(t, base.Router(), pool, "renew")
	token := tokenExpiringIn(t, userID, 6*24*time.Hour)
	recorder, _ := do(t, server.Router(), http.MethodGet, "/tiles/15/27944/12693.png", "", token)
	if got := recorder.Header().Get("Cache-Control"); got != "private, max-age=86400" {
		t.Fatalf("Cache-Control=%q, want \"private, max-age=86400\"", got)
	}
}
