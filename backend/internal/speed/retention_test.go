package speed

import (
	"context"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/db/dbtest"
)

func TestPurgeOldTraces(t *testing.T) {
	pool := dbtest.Connect(t)
	ctx := context.Background()
	userID := dbtest.InsertUser(t, pool)

	// 보관 기간은 30일이다. now 보다 정확히 30일 앞선 표본은 남고 그보다 1초 오래된 표본은 지운다.
	t.Run("trace_past_retention_deleted_boundary_trace_kept", func(t *testing.T) {
		var tripID string
		if err := pool.QueryRow(ctx, `INSERT INTO trips(user_id) VALUES ($1) RETURNING id`,
			userID).Scan(&tripID); err != nil {
			t.Fatal(err)
		}
		boundary := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		if _, err := pool.Exec(ctx, `INSERT INTO traces(trip_id, ts, lat, lon, accuracy_m, mode)
			VALUES ($1, $2, 37.55, 126.97, 5, 'walk'), ($1, $3, 37.55, 126.97, 5, 'walk')`,
			tripID, time.Date(2026, 11, 1, 11, 59, 59, 0, time.UTC), boundary); err != nil {
			t.Fatal(err)
		}
		if _, err := PurgeOldTraces(ctx, pool, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		var left int
		var oldest *time.Time
		if err := pool.QueryRow(ctx, `SELECT count(*), min(ts) FROM traces WHERE trip_id = $1`,
			tripID).Scan(&left, &oldest); err != nil {
			t.Fatal(err)
		}
		if left != 1 || oldest == nil || !oldest.Equal(boundary) {
			t.Fatalf("남은 표본 %d개 가장 오래된 %v, want 1개 %v", left, oldest, boundary)
		}
	})
}
