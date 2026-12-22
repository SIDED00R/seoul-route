package httpapi

import (
	"context"
	"net/http"
	"testing"
)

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
