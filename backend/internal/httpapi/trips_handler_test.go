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

// trace0 은 표본 시각의 기준이다. 업로드는 미래 시각만 거르므로 과거 고정 시각을 쓴다.
var trace0 = time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)

// 북쪽으로 speedMetersPerSecond m/s, 5초 간격 count 개 샘플 JSON. 위도 1도 ≈ 111,195m. 서울 안 좌표(37.55, 126.97).
func samplesJSON(started time.Time, mode string, speedMetersPerSecond float64, count int,
	accuracyMeters float64) string {
	var parts []string
	for i := 0; i < count; i++ {
		timestamp := started.Add(time.Duration(i) * 5 * time.Second).Format(time.RFC3339)
		parts = append(parts, fmt.Sprintf(
			`{"timestamp":%q,"latitude":%.8f,"longitude":126.97,"accuracy_meters":%g,"mode":%q}`,
			timestamp, 37.55+speedMetersPerSecond*5*float64(i)/111195, accuracyMeters, mode))
	}
	return `{"samples":[` + strings.Join(parts, ",") + `]}`
}

// startTrip 은 새 trip 을 발급받아 id 를 돌려준다.
func startTrip(t *testing.T, handler http.Handler, token string) string {
	t.Helper()
	recorder, out := do(t, handler, http.MethodPost, "/trips", "", token)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("trip 발급 code=%d body=%v", recorder.Code, out)
	}
	return out["trip_id"].(string)
}

// upload 는 표본 배치를 올리고 응답을 돌려준다.
func upload(t *testing.T, handler http.Handler, token, tripID, body string) (int, map[string]any) {
	t.Helper()
	recorder, out := do(t, handler, http.MethodPost, "/trips/"+tripID+"/traces", body, token)
	return recorder.Code, out
}

// storedTraces 는 trip 에 저장된 표본 수다.
func storedTraces(t *testing.T, pool *pgxpool.Pool, tripID string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM traces WHERE trip_id = $1`,
		tripID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestHandleStartTripDuringAccountDeletionSavesNothing(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()
	ctx := context.Background()
	token, userID := login(t, handler, pool, "")
	deletion := beginAccountDeletion(t, pool, userID)
	done := make(chan int, 1)
	go func() {
		recorder, _ := do(t, handler, http.MethodPost, "/trips", "", token)
		done <- recorder.Code
	}()
	time.Sleep(200 * time.Millisecond)
	if len(done) != 0 {
		t.Fatalf("탈퇴가 잠근 행을 기다리지 않고 끝났다: code=%d", <-done)
	}
	if err := deletion.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	code := <-done
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM trips WHERE user_id = $1`, userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusUnauthorized || count != 0 {
		t.Fatalf("code=%d trips=%d, want 401 0", code, count)
	}
}

func TestHandleEndTripDuringAccountDeletionSavesNothing(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()
	ctx := context.Background()
	token, userID := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	upload(t, handler, token, tripID, samplesJSON(trace0, "walk", 1.3, 30, 8))
	deletion := beginAccountDeletion(t, pool, userID)
	done := make(chan int, 1)
	go func() {
		recorder, _ := do(t, handler, http.MethodPost, "/trips/"+tripID+"/end", "", token)
		done <- recorder.Code
	}()
	time.Sleep(200 * time.Millisecond)
	if len(done) != 0 {
		t.Fatalf("탈퇴가 잠근 행을 기다리지 않고 끝났다: code=%d", <-done)
	}
	if err := deletion.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	code := <-done
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM speed_profiles WHERE user_id = $1`,
		userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusConflict || count != 0 {
		t.Fatalf("code=%d speed_profiles=%d, want 409 0", code, count)
	}
}

func TestHandleUploadTraces(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	t.Run("other_users_trip_returns_404", func(t *testing.T) {
		checkUploadTracesOtherUsersTripReturns404(t, handler, pool)
	})
	t.Run("outside_seoul_samples_skipped", func(t *testing.T) {
		checkUploadTracesOutsideSeoulSamplesSkipped(t, handler, pool)
	})
	// 궤적 30일 삭제가 ts 기준이라 미래 ts 는 그만큼 오래 남는다.
	t.Run("future_samples_beyond_clock_skew_skipped", func(t *testing.T) {
		checkUploadTracesFutureSamplesBeyondClockSkewSkipped(t, handler, pool)
	})
	// 앱은 실패한 배치를 다시 보낸다. (trip, ts) 가 같은 표본은 한 번만 남는다.
	t.Run("resent_batch_stored_once", func(t *testing.T) {
		checkUploadTracesResentBatchStoredOnce(t, handler, pool)
	})
	t.Run("activity_fields_stored_as_sent", func(t *testing.T) {
		checkUploadTracesActivityFieldsStoredAsSent(t, handler, pool)
	})
	t.Run("ended_trip_returns_409", func(t *testing.T) {
		checkUploadTracesEndedTripReturns409(t, handler, pool)
	})
}

func checkUploadTracesOtherUsersTripReturns404(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "-owner")
	other, _ := login(t, handler, pool, "-other")
	tripID := startTrip(t, handler, token)
	if code, out := upload(t, handler, other, tripID, samplesJSON(trace0, "walk", 1, 2, 5)); code != http.StatusNotFound {
		t.Fatalf("code=%d body=%v, want 404", code, out)
	}
}

func checkUploadTracesOutsideSeoulSamplesSkipped(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	busan := `{"samples":[` +
		`{"timestamp":"2026-09-13T08:00:00Z","latitude":35.1,"longitude":129.0,"accuracy_meters":5,"mode":"walk"},` +
		`{"timestamp":"2026-09-13T08:00:05Z","latitude":0,"longitude":0,"accuracy_meters":5,"mode":"walk"},` +
		`{"timestamp":"2026-09-13T08:00:10Z","latitude":37.55,"longitude":126.97,"accuracy_meters":5,` +
		`"mode":"transit"}]}`
	code, out := upload(t, handler, token, tripID, busan)
	if stored := storedTraces(t, pool, tripID); code != http.StatusOK || out["accepted"] != float64(1) ||
		out["skipped"] != float64(2) || stored != 1 {
		t.Fatalf("code=%d body=%v traces=%d, want 200 accepted 1 skipped 2 traces 1", code, out, stored)
	}
}

func checkUploadTracesFutureSamplesBeyondClockSkewSkipped(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	code, out := upload(t, handler, token, tripID, samplesJSON(time.Now().Add(6*time.Minute), "walk", 1, 1, 5))
	if stored := storedTraces(t, pool, tripID); code != http.StatusOK || out["accepted"] != float64(0) ||
		out["skipped"] != float64(1) || stored != 0 {
		t.Fatalf("code=%d body=%v traces=%d, want 200 accepted 0 skipped 1 traces 0", code, out, stored)
	}
}

func checkUploadTracesResentBatchStoredOnce(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	batch := samplesJSON(trace0, "walk", 1.6, 30, 8)
	upload(t, handler, token, tripID, batch)
	code, out := upload(t, handler, token, tripID, batch)
	if stored := storedTraces(t, pool, tripID); code != http.StatusOK || out["accepted"] != float64(30) || stored != 30 {
		t.Fatalf("재전송 code=%d body=%v traces=%d, want 200 accepted 30 traces 30", code, out, stored)
	}
}

func checkUploadTracesActivityFieldsStoredAsSent(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	body := `{"samples":[{"timestamp":"2026-09-13T09:00:00Z","latitude":37.55,"longitude":126.97,"accuracy_meters":5,` +
		`"mode":"walk","activity":"vehicle","activity_raw":"IN_VEHICLE","activity_confidence":"HIGH",` +
		`"pressure_hpa":1020.87}]}`
	if code, out := upload(t, handler, token, tripID, body); code != http.StatusOK {
		t.Fatalf("code=%d body=%v, want 200", code, out)
	}
	var activity, raw, confidence string
	var pressure float32
	if err := pool.QueryRow(context.Background(), `SELECT activity, activity_raw, activity_conf, pressure_hpa FROM traces
			WHERE trip_id = $1`, tripID).Scan(&activity, &raw, &confidence, &pressure); err != nil {
		t.Fatal(err)
	}
	if activity != "vehicle" || raw != "IN_VEHICLE" || confidence != "HIGH" || pressure != 1020.87 {
		t.Fatalf("activity=%q raw=%q conf=%q pressure=%v, want vehicle IN_VEHICLE HIGH 1020.87", activity, raw,
			confidence, pressure)
	}
}

func checkUploadTracesEndedTripReturns409(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	if recorder, out := do(t, handler, http.MethodPost, "/trips/"+tripID+"/end", "", token); recorder.Code !=
		http.StatusOK {
		t.Fatalf("종료 code=%d body=%v", recorder.Code, out)
	}
	if code, out := upload(t, handler, token, tripID, samplesJSON(trace0, "walk", 1, 2, 5)); code != http.StatusConflict {
		t.Fatalf("code=%d body=%v, want 409", code, out)
	}
}

// endTwiceConcurrently 는 같은 trip 의 /end 두 개를 동시에 보내고 둘 다 끝날 때까지 기다린다(앱이 타임아웃 뒤 재시도하면
// 서버에는 두 요청이 겹친다).
func endTwiceConcurrently(t *testing.T, handler http.Handler, pool *pgxpool.Pool, token, tripID string) {
	t.Helper()
	// 풀을 미리 데운다. 커넥션이 준비돼 있어야 둘 다 findOwnTrip 을 통과해 조건부 UPDATE 가 갈린다.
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
			do(t, handler, http.MethodPost, "/trips/"+tripID+"/end", "", token)
		}()
	}
	ends.Wait()
}

func TestHandleEndTrip(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	// 자전거 8개(7쌍)는 minPairCount 에 못 미쳐 프로파일에 반영하지 않는다.
	t.Run("insufficient_bicycle_pairs_leave_profile_unchanged", func(t *testing.T) {
		checkEndTripInsufficientBicyclePairsLeaveProfileUnchanged(t, handler, pool)
	})
	// 겹친 종료 중 하나만 프로파일에 반영된다: (5×1.2 + 1.0)/6 ≈ 1.1667, trip_count 1.
	t.Run("concurrent_ends_apply_once", func(t *testing.T) {
		checkEndTripConcurrentEndsApplyOnce(t, handler, pool)
	})
}

func end(t *testing.T, handler http.Handler, token, tripID string) (int, map[string]any) {
	t.Helper()
	recorder, out := do(t, handler, http.MethodPost, "/trips/"+tripID+"/end", "", token)
	return recorder.Code, out
}

func checkEndTripInsufficientBicyclePairsLeaveProfileUnchanged(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	upload(t, handler, token, tripID, samplesJSON(trace0, "bicycle", 4, 8, 8))
	code, out := end(t, handler, token, tripID)
	if code != http.StatusOK {
		t.Fatalf("code=%d body=%v, want 200", code, out)
	}
	bicycle := out["profile"].(map[string]any)["bicycle"].(map[string]any)
	if bicycle["trip_count"] != float64(0) || bicycle["speed_mps"] != 3.5 {
		t.Fatalf("profile bicycle=%v, want trip_count 0 speed 3.5(사전값)", bicycle)
	}
}

func checkEndTripConcurrentEndsApplyOnce(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	tripID := startTrip(t, handler, token)
	upload(t, handler, token, tripID, samplesJSON(trace0, "walk", 1.0, 30, 8))
	endTwiceConcurrently(t, handler, pool, token, tripID)
	recorder, out := do(t, handler, http.MethodGet, "/users/me/speed", "", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("code=%d body=%v, want 200", recorder.Code, out)
	}
	walk := out["walk"].(map[string]any)
	if walk["trip_count"] != float64(1) || walk["speed_mps"] != 1.166681195031263 {
		t.Fatalf("walk=%v, want trip_count 1 speed 1.166681195031263", walk)
	}
}
