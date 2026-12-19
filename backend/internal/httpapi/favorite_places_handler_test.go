package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	favoriteHome   = `{"kind":"home","label":"집","place":{"name":"서울역","latitude":37.5547,"longitude":126.9707}}`
	favoriteCustom = `{"kind":"custom","label":"테스트","place":{"name":"강남역","latitude":37.4979,"longitude":127.0276}}`
)

// createFavorite 는 즐겨찾기를 만들고 id 를 돌려준다.
func createFavorite(t *testing.T, handler http.Handler, token, body string) string {
	t.Helper()
	recorder, out := do(t, handler, http.MethodPost, "/users/me/favorites", body, token)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("즐겨찾기 생성 code=%d body=%v", recorder.Code, out)
	}
	return out["id"].(string)
}

// listFavorites 는 내 즐겨찾기 목록이다.
func listFavorites(t *testing.T, handler http.Handler, token string) []any {
	t.Helper()
	recorder, out := do(t, handler, http.MethodGet, "/users/me/favorites", "", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("즐겨찾기 목록 code=%d body=%v", recorder.Code, out)
	}
	return out["favorites"].([]any)
}

func TestHandleCreateFavoritePlace(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	t.Run("created_place_is_listed", func(t *testing.T) {
		checkCreateFavoritePlaceCreatedPlaceIsListed(t, handler, pool)
	})
	t.Run("second_home_returns_409", func(t *testing.T) {
		checkCreateFavoritePlaceSecondHomeReturns409(t, handler, pool)
	})
	for _, testCase := range invalidFavoriteCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkCreateFavoritePlaceInvalid(t, handler, pool, testCase)
		})
	}
	// 인증을 지난 뒤 탈퇴가 끝나면 저장은 사용자 행 잠금을 기다렸다가 탈퇴한 사용자로 판정해야 한다.
	t.Run("account_deleted_while_waiting_saves_nothing", func(t *testing.T) {
		checkCreateFavoritePlaceAccountDeletedWhileWaitingSavesNothing(t, handler, pool)
	})
}

func checkCreateFavoritePlaceCreatedPlaceIsListed(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	id := createFavorite(t, handler, token, favoriteHome)
	if list := listFavorites(t, handler, token); len(list) != 1 || list[0].(map[string]any)["id"] != id {
		t.Fatalf("목록=%v, want id %s 하나", list, id)
	}
}

func checkCreateFavoritePlaceSecondHomeReturns409(t *testing.T, handler http.Handler, pool *pgxpool.Pool) {
	token, _ := login(t, handler, pool, "")
	createFavorite(t, handler, token, favoriteHome)
	if recorder, out := do(t, handler, http.MethodPost, "/users/me/favorites", favoriteHome, token); recorder.Code !=
		http.StatusConflict {
		t.Fatalf("code=%d body=%v, want 409", recorder.Code, out)
	}
}

type invalidFavoriteCase struct {
	name, body string
}

var invalidFavoriteCases = []invalidFavoriteCase{
	{"unknown_kind_returns_400", `{"kind":"auto","label":"장소","place":{"name":"A","latitude":37.5,"longitude":127}}`},
	{"empty_label_returns_400", `{"kind":"custom","label":"","place":{"name":"A","latitude":37.5,"longitude":127}}`},
	{"outside_seoul_returns_400", `{"kind":"custom","label":"장소","place":{"name":"A","latitude":35.1,"longitude":129}}`},
}

func checkCreateFavoritePlaceInvalid(
	t *testing.T, handler http.Handler, pool *pgxpool.Pool, testCase invalidFavoriteCase,
) {
	token, _ := login(t, handler, pool, "")
	if recorder, out := do(t, handler, http.MethodPost, "/users/me/favorites", testCase.body, token); recorder.Code !=
		http.StatusBadRequest {
		t.Fatalf("code=%d body=%v, want 400", recorder.Code, out)
	}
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

func TestHandleUpdateFavoritePlace(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	t.Run("update_overwrites_place", func(t *testing.T) {
		token, _ := login(t, handler, pool, "")
		id := createFavorite(t, handler, token, favoriteHome)
		updated := `{"kind":"custom","label":"부모님댁","place":{"name":"부모님댁","latitude":37.4979,"longitude":127.0276}}`
		recorder, out := do(t, handler, http.MethodPut, "/users/me/favorites/"+id, updated, token)
		if recorder.Code != http.StatusOK || out["label"] != "부모님댁" || out["kind"] != "custom" {
			t.Fatalf("code=%d body=%v, want 200 custom 부모님댁", recorder.Code, out)
		}
	})
}

func TestHandleDeleteFavoritePlace(t *testing.T) {
	server, pool := testServer(t)
	handler := server.Router()

	t.Run("delete_removes_place", func(t *testing.T) {
		token, _ := login(t, handler, pool, "")
		id := createFavorite(t, handler, token, favoriteHome)
		if recorder, out := do(t, handler, http.MethodDelete, "/users/me/favorites/"+id, "", token); recorder.Code !=
			http.StatusNoContent {
			t.Fatalf("code=%d body=%v, want 204", recorder.Code, out)
		}
		if list := listFavorites(t, handler, token); len(list) != 0 {
			t.Fatalf("목록=%v, want 빈 목록", list)
		}
	})
}
