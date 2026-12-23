package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const favoriteCustom = `{"kind":"custom","label":"테스트","place":{"name":"강남역","latitude":37.4979,"longitude":127.0276}}`

// createFavorite 는 즐겨찾기를 만들고 id 를 돌려준다.
func createFavorite(t *testing.T, handler http.Handler, token, body string) string {
	t.Helper()
	recorder, out := do(t, handler, http.MethodPost, "/users/me/favorites", body, token)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("즐겨찾기 생성 code=%d body=%v", recorder.Code, out)
	}
	return out["id"].(string)
}

func TestHandleCreateFavoritePlace(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	// 인증을 지난 뒤 탈퇴가 끝나면 저장은 사용자 행 잠금을 기다렸다가 탈퇴한 사용자로 판정해야 한다.
	t.Run("account_deleted_while_waiting_saves_nothing", func(t *testing.T) {
		checkCreateFavoritePlaceAccountDeletedWhileWaitingSavesNothing(t, handler, pool)
	})
}

func checkCreateFavoritePlaceAccountDeletedWhileWaitingSavesNothing(
	t *testing.T, handler http.Handler, pool *pgxpool.Pool,
) {
	token, userID := login(t, handler, pool, "")
	transaction := beginAccountDeletion(t, pool, userID)
	done := make(chan int, 1)
	go func() {
		recorder, _ := do(t, handler, http.MethodPost, "/users/me/favorites", favoriteCustom, token)
		done <- recorder.Code
	}()
	time.Sleep(200 * time.Millisecond)
	if len(done) != 0 {
		t.Fatalf("탈퇴 잠금을 기다리지 않고 끝났다: code=%d", <-done)
	}
	if err := transaction.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	code := <-done
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM favorite_places WHERE user_id = $1`,
		userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusUnauthorized || count != 0 {
		t.Fatalf("code=%d favorites=%d, want 401 0", code, count)
	}
}
