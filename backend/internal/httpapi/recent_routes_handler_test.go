package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

type okOTP struct{}

func (okOTP) Plan(context.Context, otp.Request) ([]otp.Itinerary, error) {
	return []otp.Itinerary{{Start: "2026-09-19T09:00:00+09:00", End: "2026-09-19T09:30:00+09:00", DurationSeconds: 1800,
		Legs: []otp.Leg{{Mode: "WALK"}}}}, nil
}

const seoulToGangnam = `{"origin":{"latitude":37.5547,"longitude":126.9707,"name":"서울역"},` +
	`"destination":{"latitude":37.4979,"longitude":127.0276,"name":"강남역"}}`

// 이름 없는 서울역 출발지와 강남역 도착지.
const (
	seoulOrigin        = `"origin":{"latitude":37.5547,"longitude":126.9707}`
	gangnamDestination = `"destination":{"latitude":37.4979,"longitude":127.0276}`
)

// plan 은 /routes/plan 을 불러 성공했는지 확인한다(성공한 검색만 최근 경로에 남는다).
func plan(t *testing.T, h http.Handler, token, body string) {
	t.Helper()
	if rr, out := do(t, h, http.MethodPost, "/routes/plan", body, token); rr.Code != http.StatusOK {
		t.Fatalf("plan code=%d body=%v", rr.Code, out)
	}
}

// recentRoutes 는 /routes/recent 의 줄 목록이다.
func recentRoutes(t *testing.T, h http.Handler, token string) []any {
	t.Helper()
	rr, out := do(t, h, http.MethodGet, "/routes/recent", "", token)
	if rr.Code != http.StatusOK {
		t.Fatalf("recent code=%d body=%v", rr.Code, out)
	}
	return out["routes"].([]any)
}

func TestSaveRecentRoute(t *testing.T) {
	s, pool := testServer(t)
	s.Planner = &route.Planner{OTP: okOTP{}}
	h := s.Router()

	t.Run("same_request_updates_row_and_moves_to_top", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		plan(t, h, token, seoulToGangnam)
		plan(t, h, token, `{"origin":{"latitude":37.5547,"longitude":126.9707,"name":"서울역"},`+
			`"destination":{"latitude":37.5326,"longitude":126.9906,"name":"이태원"}}`)
		plan(t, h, token, seoulToGangnam)
		list := recentRoutes(t, h, token)
		if len(list) != 2 {
			t.Fatalf("routes=%v, want 2줄", list)
		}
		first := list[0].(map[string]any)["request"].(map[string]any)
		if first["destination"].(map[string]any)["name"] != "강남역" {
			t.Fatalf("맨 위=%v, want 강남역", first)
		}
	})
	// 앱은 저장된 요청을 그대로 다시 보내 같은 검색을 한다.
	t.Run("saved_request_plans_again", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		plan(t, h, token, seoulToGangnam)
		saved, err := json.Marshal(recentRoutes(t, h, token)[0].(map[string]any)["request"])
		if err != nil {
			t.Fatal(err)
		}
		if rr, out := do(t, h, http.MethodPost, "/routes/plan", string(saved), token); rr.Code != http.StatusOK {
			t.Fatalf("저장된 요청 %s code=%d body=%v, want 200", saved, rr.Code, out)
		}
	})
	// 경유지·구간 수단이 다르면 고른 대로 다시 검색되도록 다른 줄이다.
	t.Run("different_via_modes_or_destination_keep_separate_rows", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		plan(t, h, token, seoulToGangnam)
		plan(t, h, token, `{`+seoulOrigin+`,`+gangnamDestination+`,"via":[{"latitude":37.52,"longitude":126.92}]}`)
		plan(t, h, token, `{`+seoulOrigin+`,`+gangnamDestination+`,"segment_modes":["walk"]}`)
		plan(t, h, token, `{`+seoulOrigin+`,"destination":{"latitude":37.4979,"longitude":127.0299}}`)
		if list := recentRoutes(t, h, token); len(list) != 4 {
			t.Fatalf("routes=%v, want 4줄", list)
		}
	})
	// 좌표는 소수 5자리(약 1m)까지만 본다. 이름도 보지 않는다.
	t.Run("sub_meter_difference_shares_row", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		plan(t, h, token, seoulToGangnam)
		plan(t, h, token, `{"origin":{"latitude":37.55470004,"longitude":126.97070004},`+gangnamDestination+`}`)
		if list := recentRoutes(t, h, token); len(list) != 1 {
			t.Fatalf("routes=%v, want 1줄", list)
		}
	})
	// 탈퇴가 사용자 행을 먼저 잠그면 저장은 기다렸다가 아무것도 남기지 않는다(handleDeleteMe 와 같은 잠금 순서).
	t.Run("plan_during_account_deletion_saves_nothing", func(t *testing.T) {
		ctx := context.Background()
		token, userID := login(t, h, pool, "")
		tx := beginAccountDeletion(t, pool, userID)
		done := make(chan int, 1)
		go func() {
			rr, _ := do(t, h, http.MethodPost, "/routes/plan", seoulToGangnam, token)
			done <- rr.Code
		}()
		time.Sleep(200 * time.Millisecond)
		if len(done) != 0 {
			t.Fatalf("탈퇴가 잠근 행을 기다리지 않고 끝났다: code=%d", <-done)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM recent_routes WHERE user_id = $1`, userID); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		code := <-done
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM recent_routes WHERE user_id = $1`, userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if code != http.StatusOK || n != 0 {
			t.Fatalf("code=%d recent_routes=%d, want 200 0", code, n)
		}
	})
}

func TestHandleDeleteRecentRoutes(t *testing.T) {
	s, pool := testServer(t)
	s.Planner = &route.Planner{OTP: okOTP{}}
	h := s.Router()

	t.Run("delete_removes_all_rows", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		plan(t, h, token, seoulToGangnam)
		if rr, out := do(t, h, http.MethodDelete, "/routes/recent", "", token); rr.Code != http.StatusNoContent {
			t.Fatalf("code=%d body=%v, want 204", rr.Code, out)
		}
		if list := recentRoutes(t, h, token); len(list) != 0 {
			t.Fatalf("routes=%v, want 빈 목록", list)
		}
	})
}
