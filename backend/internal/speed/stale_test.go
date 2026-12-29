package speed

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/db/dbtest"
)

// insertWalkTrip 은 startedAt 에 시작한 trip 을 만들고, 그 시각부터 5초 간격 1.3m/s 걷기 표본 samples 개를 넣는다.
func insertWalkTrip(t *testing.T, pool *pgxpool.Pool, userID string, startedAt time.Time, samples int) string {
	t.Helper()
	ctx := context.Background()
	var id string
	if err := pool.QueryRow(ctx, `INSERT INTO trips(user_id, started_at) VALUES ($1, $2) RETURNING id`,
		userID, startedAt).Scan(&id); err != nil {
		t.Fatalf("trip 생성: %v", err)
	}
	for i := 0; i < samples; i++ {
		at := startedAt.Add(time.Duration(i) * 5 * time.Second)
		latitude := 37.5 + float64(i)*6.5/111195
		if _, err := pool.Exec(ctx,
			`INSERT INTO traces(trip_id, ts, lat, lon, accuracy_m, mode, activity)
			 VALUES ($1, $2, $3, 127.0, 8, 'walk', 'walk')`, id, at, latitude); err != nil {
			t.Fatalf("표본 삽입: %v", err)
		}
	}
	return id
}

// 오래 조용한 열린 trip 은 /end 와 같은 계산으로 닫히고, 방금 표본이 올라온 trip 은 건드리지 않는다.
func TestCloseStaleTrips(t *testing.T) {
	pool := dbtest.Connect(t)
	userID, stale, staleEmpty, fresh := insertTripsAndCloseStale(t, pool)

	t.Run("quiet_trip_with_samples_closes_and_updates_profile", func(t *testing.T) {
		checkCloseStaleTripsQuietTripWithSamplesClosesAndUpdatesProfile(t, pool, userID, stale)
	})
	t.Run("quiet_trip_without_samples_closes_without_speed", func(t *testing.T) {
		checkCloseStaleTripsQuietTripWithoutSamplesClosesWithoutSpeed(t, pool, staleEmpty)
	})
	t.Run("trip_with_recent_sample_stays_open", func(t *testing.T) {
		checkCloseStaleTripsTripWithRecentSampleStaysOpen(t, pool, fresh)
	})
}

func insertTripsAndCloseStale(t *testing.T, pool *pgxpool.Pool) (userID, stale, staleEmpty, fresh string) {
	ctx := context.Background()
	userID = dbtest.InsertUser(t, pool)
	now := time.Now()
	longAgo := now.Add(-StaleAfter - time.Hour)
	stale = insertWalkTrip(t, pool, userID, longAgo, 30)
	staleEmpty = insertWalkTrip(t, pool, userID, longAgo, 0) // 표본 0개(위치 권한 거부·바로 취소)
	fresh = insertWalkTrip(t, pool, userID, longAgo, 0)      // 시작은 오래됐지만 방금 표본이 올라온 긴 안내
	if _, err := pool.Exec(ctx,
		`INSERT INTO traces(trip_id, ts, lat, lon, accuracy_m, mode) VALUES ($1, $2, 37.5, 127.0, 8, 'walk')`,
		fresh, now.Add(-time.Minute)); err != nil {
		t.Fatalf("최근 표본: %v", err)
	}
	if _, err := CloseStaleTrips(ctx, pool, now); err != nil {
		t.Fatalf("마감: %v", err)
	}
	return userID, stale, staleEmpty, fresh
}

func queryTripState(t *testing.T, pool *pgxpool.Pool, id string) (ended bool, walk pgtype.Float8) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT ended_at IS NOT NULL, walk_speed_mps FROM trips WHERE id = $1`,
		id).Scan(&ended, &walk); err != nil {
		t.Fatalf("조회: %v", err)
	}
	return ended, walk
}

func checkCloseStaleTripsQuietTripWithSamplesClosesAndUpdatesProfile(
	t *testing.T, pool *pgxpool.Pool, userID, stale string,
) {
	ended, walk := queryTripState(t, pool, stale)
	var profileTrips int
	if err := pool.QueryRow(context.Background(),
		`SELECT n_trips FROM speed_profiles WHERE user_id = $1 AND mode = 'walk'`,
		userID).Scan(&profileTrips); err != nil {
		t.Fatalf("프로파일 조회: %v", err)
	}
	want := pgtype.Float8{Float64: 1.2999991423372383, Valid: true}
	if !ended || walk != want || profileTrips != 1 {
		t.Fatalf("ended=%v walk=%+v n_trips=%d, want true %+v 1", ended, walk, profileTrips, want)
	}
}

func checkCloseStaleTripsQuietTripWithoutSamplesClosesWithoutSpeed(
	t *testing.T, pool *pgxpool.Pool, staleEmpty string,
) {
	if ended, walk := queryTripState(t, pool, staleEmpty); !ended || walk.Valid {
		t.Fatalf("ended=%v walk=%+v, want true NULL", ended, walk)
	}
}

func checkCloseStaleTripsTripWithRecentSampleStaysOpen(t *testing.T, pool *pgxpool.Pool, fresh string) {
	if ended, _ := queryTripState(t, pool, fresh); ended {
		t.Fatal("방금 표본이 올라온 trip 을 닫았다")
	}
}
