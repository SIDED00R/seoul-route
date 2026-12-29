// Package dbtest 는 실제 PostgreSQL 이 필요한 시험에 연결과 시험용 사용자를 준다. 시험 파일만 가져다 쓴다.
package dbtest

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/db"
)

// lockConnection 은 시험 프로세스가 끝날 때까지 DB 잠금을 쥔 연결이다. 변수에 두지 않으면 GC 가 연결을 닫아 잠금이 풀린다.
var lockConnection *pgx.Conn

// lockDatabase 는 이 DB 를 쓰는 시험 패키지를 한 번에 하나만 돌린다. go test 는 패키지를 동시에 돌리고, 오래된 궤적 삭제처럼
// 다른 패키지가 넣은 행까지 지우는 시험이 있다.
var lockDatabase = sync.OnceValue(func() error {
	ctx := context.Background()
	connection, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		return err
	}
	lockConnection = connection
	_, err = connection.Exec(ctx, `SELECT pg_advisory_lock(hashtext('dbtest'))`)
	return err
})

// Connect 는 TEST_DATABASE_URL 의 DB 에 마이그레이션을 마친 풀을 준다. 변수가 없으면 시험을 건너뛴다.
func Connect(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL 없음")
	}
	if err := lockDatabase(); err != nil {
		t.Fatal(err)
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
	return pool
}

// NewSubject 는 이 시험만 쓰는 Google subject 를 만든다. 끝나면 그 사용자와, users 를 따라 지워지지 않는
// trips·speed_profiles 를 지운다.
func NewSubject(t *testing.T, pool *pgxpool.Pool, suffix string) string {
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

// InsertUser 는 이 시험만 쓰는 사용자 행을 만들고 id 를 준다.
func InsertUser(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var userID string
	if err := pool.QueryRow(context.Background(), `INSERT INTO users(google_sub) VALUES ($1) RETURNING id`,
		NewSubject(t, pool, "")).Scan(&userID); err != nil {
		t.Fatalf("사용자 생성: %v", err)
	}
	return userID
}
