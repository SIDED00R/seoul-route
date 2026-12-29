package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	t.Run("rejected_key_document_is_failure", func(t *testing.T) {
		recorder, logs := requestTileAnsweredWith(t, base, token, tileException("InvalidParameterValue", "key"))
		if recorder.Code != http.StatusBadGateway || !strings.Contains(logs, "InvalidParameterValue key") {
			t.Fatalf("code=%d logs=%q, want 502 with InvalidParameterValue key", recorder.Code, logs)
		}
	})
	t.Run("place_outside_coverage_is_not_found_without_warning", func(t *testing.T) {
		recorder, logs := requestTileAnsweredWith(t, base, token, tileException("FileNotFound", ""))
		if recorder.Code != http.StatusNotFound || strings.Contains(logs, "level=WARN") {
			t.Fatalf("code=%d logs=%q, want 404 without warning", recorder.Code, logs)
		}
	})
	t.Run("document_without_exception_code_is_failure", func(t *testing.T) {
		recorder, logs := requestTileAnsweredWith(t, base, token, "<html><body></body></html>")
		if recorder.Code != http.StatusBadGateway || !strings.Contains(logs, "not png") {
			t.Fatalf("code=%d logs=%q, want 502 with not png", recorder.Code, logs)
		}
	})
}

// tileException 은 VWorld 가 타일 대신 200 으로 주는 오류 문서다.
func tileException(code, locator string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<ExceptionReport xmlns="http://www.opengis.net/ows/1.1" version="1.1.0" xml:lang="kor">
	<Exception exceptionCode="` + code + `" locator="` + locator + `">
		<ExceptionText><![CDATA[오류]]></ExceptionText>
	</Exception>
</ExceptionReport>`
}

// requestTileAnsweredWith 는 VWorld 가 200 에 body 를 줄 때의 타일 응답과 서버 로그를 돌려준다.
func requestTileAnsweredWith(
	t *testing.T, base *Server, token, body string,
) (recorder *httptest.ResponseRecorder, logs string) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body))
	}))
	t.Cleanup(upstream.Close)
	var output bytes.Buffer
	server := freshServer(base)
	server.VWorldKey, server.VWorldBase = "KEY", upstream.URL
	server.Log = slog.New(slog.NewTextHandler(&output, nil))
	recorder, _ = do(t, server.Router(), http.MethodGet, "/tiles/15/27944/12693.png", "", token)
	return recorder, output.String()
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
	tile := "\x89PNG\r\n\x1a\nFULLTILE"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Length", strconv.Itoa(len(tile)))
		if calls == 1 { // 온전한 길이를 알리고 중간에서 끊는다
			w.Write([]byte(tile[:8]))
			return
		}
		w.Write([]byte(tile))
	}))
	t.Cleanup(upstream.Close)
	server := freshServer(base)
	server.VWorldKey, server.VWorldBase = "KEY", upstream.URL
	recorder, _ := do(t, server.Router(), http.MethodGet, "/tiles/15/27944/12693.png", "", token)
	if body := recorder.Body.String(); recorder.Code != http.StatusOK || body != tile {
		t.Fatalf("code=%d body=%q, want 200 %q", recorder.Code, body, tile)
	}
}

func checkTileResponseWithRenewedTokenIsPrivate(t *testing.T, base *Server, pool *pgxpool.Pool) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("\x89PNG\r\n\x1a\n"))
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
