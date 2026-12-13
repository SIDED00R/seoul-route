package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// 북쪽으로 v m/s, 5초 간격 n개 샘플 JSON. 위도 1도 ≈ 111,195m. 서울 안 좌표(37.55, 126.97).
func samplesJSON(t0 time.Time, mode string, v float64, n int, acc float64) string {
	var parts []string
	for i := 0; i < n; i++ {
		ts := t0.Add(time.Duration(i) * 5 * time.Second).Format(time.RFC3339)
		parts = append(parts, fmt.Sprintf(`{"ts":%q,"lat":%.8f,"lon":126.97,"accuracy_m":%g,"mode":%q}`,
			ts, 37.55+v*5*float64(i)/111195, acc, mode))
	}
	return `{"samples":[` + strings.Join(parts, ",") + `]}`
}

// trace0 은 표본 시각의 기준이다. 업로드는 미래 시각만 거르므로 과거 고정 시각을 쓴다.
var trace0 = time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)

// startTrip 은 새 trip 을 발급받아 id 를 돌려준다.
func startTrip(t *testing.T, h http.Handler, token string) string {
	t.Helper()
	rr, out := do(t, h, http.MethodPost, "/trips", "", token)
	if rr.Code != http.StatusCreated {
		t.Fatalf("trip 발급 code=%d body=%v", rr.Code, out)
	}
	return out["trip_id"].(string)
}

// upload 는 표본 배치를 올리고 응답을 돌려준다.
func upload(t *testing.T, h http.Handler, token, tripID, body string) (int, map[string]any) {
	t.Helper()
	rr, out := do(t, h, http.MethodPost, "/trips/"+tripID+"/traces", body, token)
	return rr.Code, out
}

// storedTraces 는 trip 에 저장된 표본 수다.
func storedTraces(t *testing.T, pool *pgxpool.Pool, tripID string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM traces WHERE trip_id = $1`,
		tripID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestHandleUploadTraces(t *testing.T) {
	s, pool := testServer(t)
	h := s.Router()

	t.Run("other_users_trip_returns_404", func(t *testing.T) {
		token, _ := login(t, h, pool, "-owner")
		other, _ := login(t, h, pool, "-other")
		tripID := startTrip(t, h, token)
		if code, out := upload(t, h, other, tripID, samplesJSON(trace0, "walk", 1, 2, 5)); code != http.StatusNotFound {
			t.Fatalf("code=%d body=%v, want 404", code, out)
		}
	})
	t.Run("outside_seoul_samples_skipped", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		busan := `{"samples":[{"ts":"2026-09-13T08:00:00Z","lat":35.1,"lon":129.0,"accuracy_m":5,"mode":"walk"},` +
			`{"ts":"2026-09-13T08:00:05Z","lat":0,"lon":0,"accuracy_m":5,"mode":"walk"},` +
			`{"ts":"2026-09-13T08:00:10Z","lat":37.55,"lon":126.97,"accuracy_m":5,"mode":"transit"}]}`
		code, out := upload(t, h, token, tripID, busan)
		if stored := storedTraces(t, pool, tripID); code != http.StatusOK || out["accepted"] != float64(1) ||
			out["skipped"] != float64(2) || stored != 1 {
			t.Fatalf("code=%d body=%v traces=%d, want 200 accepted 1 skipped 2 traces 1", code, out, stored)
		}
	})
	// 궤적 30일 삭제가 ts 기준이라 미래 ts 는 그만큼 오래 남는다.
	t.Run("future_samples_beyond_clock_skew_skipped", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		code, out := upload(t, h, token, tripID, samplesJSON(time.Now().Add(MaxClockSkew+time.Minute), "walk", 1, 1, 5))
		if stored := storedTraces(t, pool, tripID); code != http.StatusOK || out["accepted"] != float64(0) ||
			out["skipped"] != float64(1) || stored != 0 {
			t.Fatalf("code=%d body=%v traces=%d, want 200 accepted 0 skipped 1 traces 0", code, out, stored)
		}
	})
	invalid := []struct {
		name, body string
	}{
		{"unknown_mode_returns_400",
			`{"samples":[{"ts":"2026-09-13T09:00:00Z","lat":37.55,"lon":126.97,"accuracy_m":5,"mode":"run"}]}`},
		{"unknown_activity_returns_400",
			`{"samples":[{"ts":"2026-09-13T09:00:00Z","lat":37.55,"lon":126.97,"accuracy_m":5,"mode":"walk",` +
				`"activity":"driving"}]}`},
		// 원시 판정은 값 목록을 검사하지 않지만 길이 상한은 있다.
		{"overlong_activity_raw_returns_400",
			fmt.Sprintf(`{"samples":[{"ts":"2026-09-13T09:00:00Z","lat":37.55,"lon":126.97,"accuracy_m":5,`+
				`"mode":"walk","activity_raw":%q}]}`, strings.Repeat("A", MaxActivityRawLen+1))},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			token, _ := login(t, h, pool, "")
			tripID := startTrip(t, h, token)
			if code, out := upload(t, h, token, tripID, tc.body); code != http.StatusBadRequest {
				t.Fatalf("code=%d body=%v, want 400", code, out)
			}
		})
	}
	// 앱은 실패한 배치를 다시 보낸다. (trip, ts) 가 같은 표본은 한 번만 남는다.
	t.Run("resent_batch_stored_once", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		batch := samplesJSON(trace0, "walk", 1.6, 30, 8)
		upload(t, h, token, tripID, batch)
		code, out := upload(t, h, token, tripID, batch)
		if stored := storedTraces(t, pool, tripID); code != http.StatusOK || out["accepted"] != float64(30) || stored != 30 {
			t.Fatalf("재전송 code=%d body=%v traces=%d, want 200 accepted 30 traces 30", code, out, stored)
		}
	})
	t.Run("activity_fields_stored_as_sent", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		body := `{"samples":[{"ts":"2026-09-13T09:00:00Z","lat":37.55,"lon":126.97,"accuracy_m":5,"mode":"walk",` +
			`"activity":"vehicle","activity_raw":"IN_VEHICLE","activity_conf":"HIGH"}]}`
		if code, out := upload(t, h, token, tripID, body); code != http.StatusOK {
			t.Fatalf("code=%d body=%v, want 200", code, out)
		}
		var activity, raw, conf string
		if err := pool.QueryRow(context.Background(), `SELECT activity, activity_raw, activity_conf FROM traces
			WHERE trip_id = $1`, tripID).Scan(&activity, &raw, &conf); err != nil {
			t.Fatal(err)
		}
		if activity != "vehicle" || raw != "IN_VEHICLE" || conf != "HIGH" {
			t.Fatalf("activity=%q raw=%q conf=%q, want vehicle IN_VEHICLE HIGH", activity, raw, conf)
		}
	})
	t.Run("ended_trip_returns_409", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		if rr, out := do(t, h, http.MethodPost, "/trips/"+tripID+"/end", "", token); rr.Code != http.StatusOK {
			t.Fatalf("종료 code=%d body=%v", rr.Code, out)
		}
		if code, out := upload(t, h, token, tripID, samplesJSON(trace0, "walk", 1, 2, 5)); code != http.StatusConflict {
			t.Fatalf("code=%d body=%v, want 409", code, out)
		}
	})
}

// endTwiceConcurrently 는 같은 trip 의 /end 두 개를 동시에 보내고 둘 다 끝날 때까지 기다린다(앱이 타임아웃 뒤 재시도하면
// 서버에는 두 요청이 겹친다).
func endTwiceConcurrently(t *testing.T, h http.Handler, pool *pgxpool.Pool, token, tripID string) {
	t.Helper()
	// 풀을 미리 데운다. 커넥션이 준비돼 있어야 둘 다 ownTrip 을 통과해 조건부 UPDATE 가 갈린다.
	var warm sync.WaitGroup
	for range 4 {
		warm.Add(1)
		go func() {
			defer warm.Done()
			pool.Exec(context.Background(), `SELECT pg_sleep(0.3)`)
		}()
	}
	warm.Wait()
	var ends sync.WaitGroup
	for range 2 {
		ends.Add(1)
		go func() {
			defer ends.Done()
			do(t, h, http.MethodPost, "/trips/"+tripID+"/end", "", token)
		}()
	}
	ends.Wait()
}

func TestHandleEndTrip(t *testing.T) {
	s, pool := testServer(t)
	h := s.Router()
	end := func(t *testing.T, token, tripID string) (int, map[string]any) {
		t.Helper()
		rr, out := do(t, h, http.MethodPost, "/trips/"+tripID+"/end", "", token)
		return rr.Code, out
	}

	// 프로파일 걷기: (5×사전값 1.2 + 이번 trip 약 1.6)/6 ≈ 1.2667.
	t.Run("walk_speed_shrinks_into_profile", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		upload(t, h, token, tripID, samplesJSON(trace0, "walk", 1.6, 30, 8))
		code, out := end(t, token, tripID)
		if code != http.StatusOK {
			t.Fatalf("code=%d body=%v, want 200", code, out)
		}
		walk := out["profile"].(map[string]any)["walk"].(map[string]any)
		if walk["n_trips"] != float64(1) || walk["speed_mps"] != 1.2666824990648322 {
			t.Fatalf("profile walk=%v, want n_trips 1 speed 1.2666824990648322", walk)
		}
	})
	// 자전거 8개(7쌍)는 MinPairs 에 못 미쳐 프로파일에 반영하지 않는다.
	t.Run("insufficient_bicycle_pairs_leave_profile_unchanged", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		upload(t, h, token, tripID, samplesJSON(trace0, "bicycle", 4, 8, 8))
		code, out := end(t, token, tripID)
		if code != http.StatusOK {
			t.Fatalf("code=%d body=%v, want 200", code, out)
		}
		bicycle := out["profile"].(map[string]any)["bicycle"].(map[string]any)
		if bicycle["n_trips"] != float64(0) || bicycle["speed_mps"] != 3.5 {
			t.Fatalf("profile bicycle=%v, want n_trips 0 speed 3.5(사전값)", bicycle)
		}
	})
	// 겹친 종료 중 하나만 프로파일에 반영된다: (5×1.2 + 1.0)/6 ≈ 1.1667, n_trips 1.
	t.Run("concurrent_ends_apply_once", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		tripID := startTrip(t, h, token)
		upload(t, h, token, tripID, samplesJSON(trace0, "walk", 1.0, 30, 8))
		endTwiceConcurrently(t, h, pool, token, tripID)
		rr, out := do(t, h, http.MethodGet, "/users/me/speed", "", token)
		if rr.Code != http.StatusOK {
			t.Fatalf("code=%d body=%v, want 200", rr.Code, out)
		}
		walk := out["walk"].(map[string]any)
		if walk["n_trips"] != float64(1) || walk["speed_mps"] != 1.166681195031263 {
			t.Fatalf("walk=%v, want n_trips 1 speed 1.166681195031263", walk)
		}
	})
}
