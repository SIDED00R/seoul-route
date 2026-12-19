package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/auth"
	"github.com/SIDED00R/seoul-route/backend/internal/db"
)

var testJWTSecret = strings.Repeat("t", 32)

// 실제 PostgreSQL 이 필요하다. TEST_DATABASE_URL 이 없으면 건너뛴다.
func testServer(t *testing.T) (*Server, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL 없음")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"__typename":"QueryType"}}`))
	}))
	t.Cleanup(otp.Close)
	return &Server{
		DB: pool, JWT: auth.NewJWT(testJWTSecret), Google: fakeGoogle{},
		OTPURL: otp.URL, HTTP: otp.Client(), Log: slog.New(slog.NewTextHandler(os.Stderr, nil)),
	}, pool
}

// freshServer 는 base 와 같은 DB·JWT 를 쓰는 새 서버다. base 에서 받은 토큰이 그대로 통하고, 랜드마크 캐시는 비어 있다.
func freshServer(base *Server) *Server {
	return &Server{DB: base.DB, JWT: base.JWT, HTTP: &http.Client{}, Log: slog.New(slog.DiscardHandler)}
}

// fakeGoogle: "good:<subject>" 형식만 통과시킨다(이메일 <subject>@example.com, 확인됨). "unverified:<subject>" 는
// 미확인 이메일.
type fakeGoogle struct{}

func (fakeGoogle) Verify(_ context.Context, token string) (auth.Identity, error) {
	if subject, ok := strings.CutPrefix(token, "good:"); ok {
		return auth.Identity{Subject: subject, Email: subject + "@example.com", EmailVerified: true}, nil
	}
	if subject, ok := strings.CutPrefix(token, "unverified:"); ok {
		return auth.Identity{Subject: subject, Email: subject + "@example.com", EmailVerified: false}, nil
	}
	return auth.Identity{}, errors.New("bad token")
}

func do(
	t *testing.T,
	handler http.Handler,
	method, path, body, bearer string,
) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var out map[string]any
	if recorder.Body.Len() > 0 {
		json.Unmarshal(recorder.Body.Bytes(), &out)
	}
	return recorder, out
}

// newTestSubject 는 이 테스트만 쓰는 Google subject 를 만든다. 끝나면 그 사용자와, users 를 따라 지워지지 않는
// trips·speed_profiles 를 지운다.
func newTestSubject(t *testing.T, pool *pgxpool.Pool, suffix string) string {
	t.Helper()
	subject := strings.ReplaceAll(t.Name(), "/", "-") + suffix + "-" + time.Now().Format("150405.000000")
	t.Cleanup(func() {
		ctx := context.Background()
		pool.Exec(ctx, `DELETE FROM speed_profiles WHERE user_id IN (SELECT id FROM users WHERE google_sub = $1)`, subject)
		pool.Exec(ctx, `DELETE FROM trips WHERE user_id IN (SELECT id FROM users WHERE google_sub = $1)`, subject)
		pool.Exec(ctx, `DELETE FROM users WHERE google_sub = $1`, subject)
	})
	return subject
}

// login 은 새 사용자로 로그인해 토큰과 사용자 id 를 돌려준다.
func login(t *testing.T, handler http.Handler, pool *pgxpool.Pool, suffix string) (token, userID string) {
	t.Helper()
	subject := newTestSubject(t, pool, suffix)
	recorder, out := do(t, handler, http.MethodPost, "/auth/google", `{"id_token":"good:`+subject+`"}`, "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("로그인 code=%d body=%v", recorder.Code, out)
	}
	return out["token"].(string), out["user_id"].(string)
}

// tokenExpiringIn 은 testServer 의 비밀키로 서명해 지금부터 remaining 뒤에 만료되는 userID 의 토큰이다.
func tokenExpiringIn(t *testing.T, userID string, remaining time.Duration) string {
	t.Helper()
	claims := jwt.RegisteredClaims{Issuer: "seoul-route", Subject: userID,
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(remaining))}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// beginAccountDeletion 은 handleDeleteMe 처럼 사용자 행을 잠가 deleted_at 을 찍고 아직 커밋하지 않은 트랜잭션이다.
// 커밋 전에는 requireAuth 가 사용자를 살아 있다고 보므로, 탈퇴와 겹친 요청을 재현한다.
func beginAccountDeletion(t *testing.T, pool *pgxpool.Pool, userID string) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	transaction, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { transaction.Rollback(ctx) })
	if _, err := transaction.Exec(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	return transaction
}

// fixedServer 는 모든 요청에 body 로 답하는 외부 API 대역의 주소다. query 가 nil 이 아니면 마지막 요청의 쿼리를 담는다.
func fixedServer(t *testing.T, body string, query *url.Values) string {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if query != nil {
			*query = r.URL.Query()
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(upstream.Close)
	return upstream.URL
}

func TestRequireAuth(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	t.Run("missing_bearer_returns_401", func(t *testing.T) {
		checkRequireAuthMissingBearerReturns401(t, handler)
	})
	t.Run("valid_token_passes_with_its_user_id", func(t *testing.T) {
		checkRequireAuthValidTokenPassesWithItsUserID(t, handler, pool)
	})
	t.Run("token_expiring_just_within_seven_days_gets_renewed_token", func(t *testing.T) {
		checkRequireAuthTokenExpiringJustWithinSevenDaysGetsRenewedToken(t, server, handler, pool)
	})
	t.Run("token_expiring_just_after_seven_days_gets_no_renewed_token", func(t *testing.T) {
		checkRequireAuthTokenExpiringJustAfterSevenDaysGetsNoRenewedToken(t, handler, pool)
	})
	t.Run("expired_token_returns_401_without_renewal", func(t *testing.T) {
		checkRequireAuthExpiredTokenReturns401WithoutRenewal(t, handler, pool)
	})
	t.Run("unknown_user_with_expiring_token_returns_401_without_renewal", func(t *testing.T) {
		checkRequireAuthUnknownUserWithExpiringTokenReturns401WithoutRenewal(t, handler)
	})
	t.Run("deleted_user_with_expiring_token_returns_401_without_renewal", func(t *testing.T) {
		checkRequireAuthDeletedUserWithExpiringTokenReturns401WithoutRenewal(t, handler, pool)
	})
	// 앱은 401 을 토큰이 없거나 만료된 것으로 안내하므로 DB 장애는 401 이 아니어야 한다.
	t.Run("unreachable_db_returns_503", func(t *testing.T) {
		checkRequireAuthUnreachableDBReturns503(t, server)
	})
}

func checkRequireAuthMissingBearerReturns401(t *testing.T, handler http.Handler) {
	if recorder, out := do(t, handler, http.MethodGet, "/users/me", "", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("code=%d body=%v, want 401", recorder.Code, out)
	}
}

func checkRequireAuthValidTokenPassesWithItsUserID(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, userID := login(t, handler, pool, "")
	recorder, out := do(t, handler, http.MethodGet, "/users/me", "", token)
	if recorder.Code != http.StatusOK || out["user_id"] != userID {
		t.Fatalf("code=%d body=%v, want 200 user_id=%s", recorder.Code, out, userID)
	}
}

func checkRequireAuthTokenExpiringJustWithinSevenDaysGetsRenewedToken(
	t *testing.T, server *Server, handler http.Handler, pool *pgxpool.Pool,
) {
	_, userID := login(t, handler, pool, "")
	token := tokenExpiringIn(t, userID, 7*24*time.Hour-time.Minute)
	recorder, out := do(t, handler, http.MethodGet, "/users/me", "", token)
	renewed := recorder.Header().Get("Renewed-Token")
	renewedUser, expiresAt, err := server.JWT.Verify(renewed)
	if recorder.Code != http.StatusOK || err != nil || renewedUser != userID ||
		expiresAt.Before(time.Now().Add(29*24*time.Hour)) {
		t.Fatalf("code=%d body=%v renewed user=%q expires=%v err=%v, want 200 and a 30-day token for %s",
			recorder.Code, out, renewedUser, expiresAt, err, userID)
	}
}

func checkRequireAuthTokenExpiringJustAfterSevenDaysGetsNoRenewedToken(
	t *testing.T, handler http.Handler, pool *pgxpool.Pool,
) {
	_, userID := login(t, handler, pool, "")
	token := tokenExpiringIn(t, userID, 7*24*time.Hour+time.Minute)
	recorder, out := do(t, handler, http.MethodGet, "/users/me", "", token)
	if renewed := recorder.Header().Get("Renewed-Token"); recorder.Code != http.StatusOK || renewed != "" {
		t.Fatalf("code=%d body=%v renewed=%q, want 200 and no renewed token", recorder.Code, out, renewed)
	}
}

func checkRequireAuthExpiredTokenReturns401WithoutRenewal(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	_, userID := login(t, handler, pool, "")
	token := tokenExpiringIn(t, userID, -time.Minute)
	recorder, out := do(t, handler, http.MethodGet, "/users/me", "", token)
	if renewed := recorder.Header().Get("Renewed-Token"); recorder.Code != http.StatusUnauthorized || renewed != "" {
		t.Fatalf("code=%d body=%v renewed=%q, want 401 and no renewed token", recorder.Code, out, renewed)
	}
}

func checkRequireAuthUnknownUserWithExpiringTokenReturns401WithoutRenewal(t *testing.T, handler http.Handler) {
	token := tokenExpiringIn(t, "11111111-1111-1111-1111-111111111111", 6*24*time.Hour)
	recorder, out := do(t, handler, http.MethodGet, "/users/me", "", token)
	if renewed := recorder.Header().Get("Renewed-Token"); recorder.Code != http.StatusUnauthorized || renewed != "" {
		t.Fatalf("code=%d body=%v renewed=%q, want 401 and no renewed token", recorder.Code, out, renewed)
	}
}

func checkRequireAuthDeletedUserWithExpiringTokenReturns401WithoutRenewal(
	t *testing.T, handler http.Handler, pool *pgxpool.Pool,
) {
	_, userID := login(t, handler, pool, "")
	if _, err := pool.Exec(context.Background(), `UPDATE users SET deleted_at = now() WHERE id = $1`,
		userID); err != nil {
		t.Fatal(err)
	}
	token := tokenExpiringIn(t, userID, 6*24*time.Hour)
	recorder, out := do(t, handler, http.MethodGet, "/users/me", "", token)
	if renewed := recorder.Header().Get("Renewed-Token"); recorder.Code != http.StatusUnauthorized || renewed != "" {
		t.Fatalf("code=%d body=%v renewed=%q, want 401 and no renewed token", recorder.Code, out, renewed)
	}
}

func checkRequireAuthUnreachableDBReturns503(t *testing.T, server *Server) {
	down, err := pgxpool.New(context.Background(),
		"postgres://seoul:seoul@127.0.0.1:1/none?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(down.Close)
	unreachable := &Server{DB: down, JWT: server.JWT, Log: slog.New(slog.DiscardHandler)}
	token, err := server.JWT.Issue("11111111-1111-1111-1111-111111111111")
	if err != nil {
		t.Fatal(err)
	}
	recorder, out := do(t, unreachable.Router(), http.MethodGet, "/users/me", "", token)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("code=%d body=%v, want 503", recorder.Code, out)
	}
}

func TestHandleDeleteMe(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	t.Run("delete_marks_account_and_removes_traces", func(t *testing.T) {
		ctx := context.Background()
		token, userID := login(t, handler, pool, "")
		var tripID string
		if err := pool.QueryRow(ctx, `INSERT INTO trips(user_id) VALUES ($1) RETURNING id`,
			userID).Scan(&tripID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO traces(trip_id, ts, lat, lon, accuracy_m, mode)
			VALUES ($1, now(), 37.55, 126.97, 5, 'walk')`, tripID); err != nil {
			t.Fatal(err)
		}
		if recorder, out := do(t, handler, http.MethodDelete, "/users/me", "", token); recorder.Code != http.StatusNoContent {
			t.Fatalf("code=%d body=%v, want 204", recorder.Code, out)
		}
		var deleted bool
		var traces int
		if err := pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL, (SELECT count(*) FROM traces WHERE trip_id = $2)
			FROM users WHERE id = $1`, userID, tripID).Scan(&deleted, &traces); err != nil {
			t.Fatal(err)
		}
		if !deleted || traces != 0 {
			t.Fatalf("deleted=%v traces=%d, want true 0", deleted, traces)
		}
	})
}
