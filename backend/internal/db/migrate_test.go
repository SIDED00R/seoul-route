package db_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/db"
)

const recentRoutesRequestKeys = "migrations/0007_recent_routes_request_keys.sql"

// 0007 이전 서버가 저장한 최근 경로는 좌표와 체류 시간을 옛 키로 들고 있다.
func TestMigrate(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL 없음")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}

	t.Run("recent_route_saved_with_old_keys_gets_new_keys", func(t *testing.T) {
		checkMigrateRecentRouteSavedWithOldKeysGetsNewKeys(t, pool)
	})
}

func insertMigrateUser(t *testing.T, pool *pgxpool.Pool) string {
	ctx := context.Background()
	// 중간에 죽은 실행이 남긴 사용자가 있으면 google_sub 가 겹치므로 먼저 지운다.
	deleteUser := func() { pool.Exec(ctx, `DELETE FROM users WHERE google_sub = 'migrate-0007'`) }
	deleteUser()
	t.Cleanup(deleteUser)
	var userID string
	if err := pool.QueryRow(ctx, `INSERT INTO users(google_sub) VALUES ('migrate-0007') RETURNING id`).
		Scan(&userID); err != nil {
		t.Fatal(err)
	}
	return userID
}

var savedWithOldKeys = map[string]string{
	"with_via": `{"origin":{"lat":37.5547,"lon":126.9707,"name":"서울역","on_board":true},` +
		`"destination":{"lat":37.4979,"lon":127.0276,"name":"강남역"},` +
		`"via":[{"lat":37.52,"lon":126.92,"stay_min":30},{"lat":37.51,"lon":126.94}],` +
		`"segment_modes":["walk","any","bike"]}`,
	"without_via": `{"origin":{"lat":37.5547,"lon":126.9707},"destination":{"lat":37.4979,"lon":127.0276},` +
		`"via":null,"segment_modes":null}`,
}

var wantWithNewKeys = map[string]string{
	"with_via": `{"origin":{"latitude":37.5547,"longitude":126.9707,"name":"서울역","on_board":true},` +
		`"destination":{"latitude":37.4979,"longitude":127.0276,"name":"강남역"},` +
		`"via":[{"latitude":37.52,"longitude":126.92,"stay_minutes":30},{"latitude":37.51,"longitude":126.94}],` +
		`"segment_modes":["walk","any","bike"]}`,
	"without_via": `{"origin":{"latitude":37.5547,"longitude":126.9707},` +
		`"destination":{"latitude":37.4979,"longitude":127.0276},"via":null,"segment_modes":null}`,
}

func checkMigrateRecentRouteSavedWithOldKeysGetsNewKeys(t *testing.T, pool *pgxpool.Pool) {
	ctx := context.Background()
	userID := insertMigrateUser(t, pool)
	for key, request := range savedWithOldKeys {
		if _, err := pool.Exec(ctx, `INSERT INTO recent_routes(user_id, dedup_key, request) VALUES ($1, $2, $3)`,
			userID, key, request); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations WHERE name = $1`, recentRoutesRequestKeys); err != nil {
		t.Fatal(err)
	}

	applied, err := db.Migrate(ctx, pool)

	if err != nil || !reflect.DeepEqual(applied, []string{recentRoutesRequestKeys}) {
		t.Fatalf("applied=%v err=%v, want [%s]", applied, err, recentRoutesRequestKeys)
	}
	for key, wantRequest := range wantWithNewKeys {
		var got []byte
		if err := pool.QueryRow(ctx, `SELECT request FROM recent_routes WHERE user_id = $1 AND dedup_key = $2`,
			userID, key).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(decode(t, got), decode(t, []byte(wantRequest))) {
			t.Errorf("%s request=%s, want %s", key, got, wantRequest)
		}
	}
}

func decode(t *testing.T, body []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return value
}
