package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/auth"
)

func TestHandleAuthGoogle(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	t.Run("same_sub_returns_same_user", func(t *testing.T) {
		checkAuthGoogleSameSubjectReturnsSameUser(t, handler, pool)
	})
	t.Run("deleted_account_returns_401", func(t *testing.T) {
		checkAuthGoogleDeletedAccountReturns401(t, handler, pool)
	})
	t.Run("unlisted_email_returns_403_without_user_row", func(t *testing.T) {
		checkAuthGoogleUnlistedEmailReturns403WithoutUserRow(t, server, handler, pool)
	})
	t.Run("unverified_listed_email_returns_403_without_user_row", func(t *testing.T) {
		checkAuthGoogleUnverifiedListedEmailReturns403WithoutUserRow(t, server, handler, pool)
	})
}

func signIn(t *testing.T, handler http.Handler, idToken string) (int, map[string]any) {
	t.Helper()
	recorder, out := do(t, handler, http.MethodPost, "/auth/google", `{"id_token":"`+idToken+`"}`, "")
	return recorder.Code, out
}

// allow 는 이 하위 테스트 동안만 허용목록(AUTH_ALLOWED_EMAILS)을 건다.
func allow(t *testing.T, server *Server, emails string) {
	server.Allowed = auth.ParseEmailAllowlist(emails)
	t.Cleanup(func() { server.Allowed = auth.EmailAllowlist{} })
}

func countUsers(t *testing.T, pool *pgxpool.Pool, subject string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE google_sub = $1`,
		subject).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func checkAuthGoogleSameSubjectReturnsSameUser(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	subject := newTestSubject(t, pool, "")
	_, first := signIn(t, handler, "good:"+subject)
	_, second := signIn(t, handler, "good:"+subject)
	if first["user_id"] == nil || second["user_id"] != first["user_id"] {
		t.Fatalf("user_id first=%v second=%v, want same", first["user_id"], second["user_id"])
	}
}

func checkAuthGoogleDeletedAccountReturns401(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	subject := newTestSubject(t, pool, "")
	signIn(t, handler, "good:"+subject)
	if _, err := pool.Exec(context.Background(), `UPDATE users SET deleted_at = now() WHERE google_sub = $1`,
		subject); err != nil {
		t.Fatal(err)
	}
	if code, out := signIn(t, handler, "good:"+subject); code != http.StatusUnauthorized {
		t.Fatalf("code=%d body=%v, want 401", code, out)
	}
}

func checkAuthGoogleUnlistedEmailReturns403WithoutUserRow(
	t *testing.T, server *Server, handler http.Handler, pool *pgxpool.Pool,
) {
	subject := newTestSubject(t, pool, "")
	allow(t, server, "someone-else@example.com")
	code, out := signIn(t, handler, "good:"+subject)
	if users := countUsers(t, pool, subject); code != http.StatusForbidden || users != 0 {
		t.Fatalf("code=%d users=%d body=%v, want 403 0", code, users, out)
	}
}

func checkAuthGoogleUnverifiedListedEmailReturns403WithoutUserRow(
	t *testing.T, server *Server, handler http.Handler, pool *pgxpool.Pool,
) {
	subject := newTestSubject(t, pool, "")
	allow(t, server, subject+"@example.com")
	code, out := signIn(t, handler, "unverified:"+subject)
	if users := countUsers(t, pool, subject); code != http.StatusForbidden || users != 0 {
		t.Fatalf("code=%d users=%d body=%v, want 403 0", code, users, out)
	}
}
