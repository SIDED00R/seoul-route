package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

const seoulToGangnam = `{"origin":{"latitude":37.5547,"longitude":126.9707,"name":"서울역"},` +
	`"destination":{"latitude":37.4979,"longitude":127.0276,"name":"강남역"}}`

// 이름 없는 서울역 출발지와 강남역 도착지.
const (
	seoulOrigin        = `"origin":{"latitude":37.5547,"longitude":126.9707}`
	gangnamDestination = `"destination":{"latitude":37.4979,"longitude":127.0276}`
)

type okOTP struct{}

func (okOTP) Plan(context.Context, otp.Request) ([]otp.Itinerary, error) {
	return []otp.Itinerary{{Start: "2026-09-19T09:00:00+09:00", End: "2026-09-19T09:30:00+09:00", DurationSeconds: 1800,
		Legs: []otp.Leg{{Mode: "WALK"}}}}, nil
}

// saveRecent 는 검색 조건을 /routes/recent 에 저장하고 성공했는지 확인한다.
func saveRecent(t *testing.T, handler http.Handler, token, body string) {
	t.Helper()
	recorder, out := do(t, handler, http.MethodPost, "/routes/recent", body, token)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("save code=%d body=%v", recorder.Code, out)
	}
}

// recentRoutes 는 /routes/recent 의 줄 목록이다.
func recentRoutes(t *testing.T, handler http.Handler, token string) []any {
	t.Helper()
	recorder, out := do(t, handler, http.MethodGet, "/routes/recent", "", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("recent code=%d body=%v", recorder.Code, out)
	}
	return out["routes"].([]any)
}

func TestSaveRecentRoute(t *testing.T) {
	server, pool := testServer(t)
	server.Planner = &route.Planner{OTP: okOTP{}}
	handler := server.Router()

	t.Run("same_destination_updates_row_and_moves_to_top", func(t *testing.T) {
		checkSaveRecentRouteSameDestinationUpdatesRowAndMovesToTop(t, handler, pool)
	})
	t.Run("row_saved_before_grouping_by_destination_is_hidden", func(t *testing.T) {
		checkRecentRoutesHideOlderRowOfSameDestination(t, handler, pool)
	})
	t.Run("plan_saves_nothing", func(t *testing.T) {
		checkPlanSavesNoRecentRoute(t, handler, pool)
	})
	t.Run("building_seconds_not_saved", func(t *testing.T) {
		checkSaveRecentRouteBuildingSecondsNotSaved(t, handler, pool)
	})
	t.Run("invalid_request_rejected", func(t *testing.T) {
		checkSaveRecentRouteInvalidRequestRejected(t, handler, pool)
	})
	// 탈퇴가 사용자 행을 먼저 잠그면 저장은 기다렸다가 아무것도 남기지 않는다(handleDeleteMe 와 같은 잠금 순서).
	t.Run("save_during_account_deletion_saves_nothing", func(t *testing.T) {
		checkSaveRecentRouteDuringAccountDeletionSavesNothing(t, handler, pool)
	})
}

// checkTwoDestinationsWithGangnamOnTop 은 최근 목적지가 둘이고 맨 위가 강남역인지 본다.
func checkTwoDestinationsWithGangnamOnTop(t *testing.T, list []any) {
	t.Helper()
	if len(list) != 2 {
		t.Fatalf("routes=%v, want 2줄", list)
	}
	first := list[0].(map[string]any)["request"].(map[string]any)
	if first["destination"].(map[string]any)["name"] != "강남역" {
		t.Fatalf("맨 위=%v, want 강남역", first)
	}
}

func checkSaveRecentRouteSameDestinationUpdatesRowAndMovesToTop(
	t *testing.T, handler http.Handler, pool *pgxpool.Pool,
) {
	token, _ := login(t, handler, pool, "")
	saveRecent(t, handler, token, `{"origin":{"latitude":37.5326,"longitude":126.9906},`+gangnamDestination+
		`,"via":[{"latitude":37.52,"longitude":126.92}],"segment_modes":["walk","any"]}`)
	saveRecent(t, handler, token, `{`+seoulOrigin+`,"destination":{"latitude":37.5326,"longitude":126.9906}}`)
	saveRecent(t, handler, token, seoulToGangnam)
	checkTwoDestinationsWithGangnamOnTop(t, recentRoutes(t, handler, token))
}

func checkRecentRoutesHideOlderRowOfSameDestination(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, userID := login(t, handler, pool, "")
	const insertQuery = `INSERT INTO recent_routes(user_id, dedup_key, request, searched_at)
		VALUES ($1, '옛 열쇠', $2, now() - interval '1 day')`
	old := `{` + seoulOrigin + `,` + gangnamDestination + `}`
	if _, err := pool.Exec(context.Background(), insertQuery, userID, old); err != nil {
		t.Fatal(err)
	}
	saveRecent(t, handler, token, `{`+seoulOrigin+`,"destination":{"latitude":37.5326,"longitude":126.9906}}`)
	saveRecent(t, handler, token, seoulToGangnam)
	checkTwoDestinationsWithGangnamOnTop(t, recentRoutes(t, handler, token))
}

func checkPlanSavesNoRecentRoute(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	recorder, out := do(t, handler, http.MethodPost, "/routes/plan", seoulToGangnam, token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("code=%d body=%v, want 200", recorder.Code, out)
	}
	if list := recentRoutes(t, handler, token); len(list) != 0 {
		t.Fatalf("routes=%v, want 0줄", list)
	}
}

func checkSaveRecentRouteBuildingSecondsNotSaved(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, userID := login(t, handler, pool, "")
	saveRecent(t, handler, token, `{`+seoulOrigin+`,`+gangnamDestination+`,"via":[{"latitude":37.52,"longitude":126.92}]}`)
	saveRecent(t, handler, token, `{"origin":{"latitude":37.5547,"longitude":126.9707,"building_seconds":100},`+
		`"destination":{"latitude":37.4979,"longitude":127.0276,"building_seconds":200},`+
		`"via":[{"latitude":37.52,"longitude":126.92,"building_seconds":300}]}`)
	var count, withBuildingSeconds int
	const countQuery = `SELECT count(*), count(*) FILTER (WHERE request::text LIKE '%building_seconds%')
		FROM recent_routes WHERE user_id = $1`
	if err := pool.QueryRow(context.Background(), countQuery, userID).Scan(&count, &withBuildingSeconds); err != nil {
		t.Fatal(err)
	}
	if count != 1 || withBuildingSeconds != 0 {
		t.Fatalf("줄=%d building_seconds 가 남은 줄=%d, want 1 0", count, withBuildingSeconds)
	}
}

func checkSaveRecentRouteInvalidRequestRejected(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	outsideSeoul := `{` + seoulOrigin + `,"destination":{"latitude":35.1,"longitude":129.0}}`
	wrongType := `{` + seoulOrigin + `,` + gangnamDestination + `,"via":3}`
	for _, body := range []string{wrongType, outsideSeoul} {
		if recorder, _ := do(t, handler, http.MethodPost, "/routes/recent", body, token); recorder.Code !=
			http.StatusBadRequest {
			t.Fatalf("요청 %s code=%d, want 400", body, recorder.Code)
		}
	}
	if list := recentRoutes(t, handler, token); len(list) != 0 {
		t.Fatalf("routes=%v, want 0줄", list)
	}
}

func checkSaveRecentRouteDuringAccountDeletionSavesNothing(
	t *testing.T, handler http.Handler, pool *pgxpool.Pool,
) {
	ctx := context.Background()
	token, userID := login(t, handler, pool, "")
	transaction := beginAccountDeletion(t, pool, userID)
	done := make(chan int, 1)
	go func() {
		recorder, _ := do(t, handler, http.MethodPost, "/routes/recent", seoulToGangnam, token)
		done <- recorder.Code
	}()
	time.Sleep(200 * time.Millisecond)
	if len(done) != 0 {
		t.Fatalf("탈퇴가 잠근 행을 기다리지 않고 끝났다: code=%d", <-done)
	}
	if _, err := transaction.Exec(ctx, `DELETE FROM recent_routes WHERE user_id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	if err := transaction.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	code := <-done
	var count int
	const countQuery = `SELECT count(*) FROM recent_routes WHERE user_id = $1`
	if err := pool.QueryRow(ctx, countQuery, userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusNoContent || count != 0 {
		t.Fatalf("code=%d recent_routes=%d, want 204 0", code, count)
	}
}
