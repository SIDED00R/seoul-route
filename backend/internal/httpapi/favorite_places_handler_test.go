package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"
)

const (
	favoriteHome   = `{"kind":"home","label":"집","place":{"name":"서울역","latitude":37.5547,"longitude":126.9707}}`
	favoriteCustom = `{"kind":"custom","label":"테스트","place":{"name":"강남역","latitude":37.4979,"longitude":127.0276}}`
)

// createFavorite 는 즐겨찾기를 만들고 id 를 돌려준다.
func createFavorite(t *testing.T, h http.Handler, token, body string) string {
	t.Helper()
	rr, out := do(t, h, http.MethodPost, "/users/me/favorites", body, token)
	if rr.Code != http.StatusCreated {
		t.Fatalf("즐겨찾기 생성 code=%d body=%v", rr.Code, out)
	}
	return out["id"].(string)
}

// listFavorites 는 내 즐겨찾기 목록이다.
func listFavorites(t *testing.T, h http.Handler, token string) []any {
	t.Helper()
	rr, out := do(t, h, http.MethodGet, "/users/me/favorites", "", token)
	if rr.Code != http.StatusOK {
		t.Fatalf("즐겨찾기 목록 code=%d body=%v", rr.Code, out)
	}
	return out["favorites"].([]any)
}

func TestHandleCreateFavoritePlace(t *testing.T) {
	s, pool := testServer(t)
	h := s.Router()

	t.Run("created_place_is_listed", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		id := createFavorite(t, h, token, favoriteHome)
		if list := listFavorites(t, h, token); len(list) != 1 || list[0].(map[string]any)["id"] != id {
			t.Fatalf("목록=%v, want id %s 하나", list, id)
		}
	})
	t.Run("second_home_returns_409", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		createFavorite(t, h, token, favoriteHome)
		if rr, out := do(t, h, http.MethodPost, "/users/me/favorites", favoriteHome, token); rr.Code != http.StatusConflict {
			t.Fatalf("code=%d body=%v, want 409", rr.Code, out)
		}
	})
	invalid := []struct {
		name, body string
	}{
		{"unknown_kind_returns_400", `{"kind":"auto","label":"장소","place":{"name":"A","latitude":37.5,"longitude":127}}`},
		{"empty_label_returns_400", `{"kind":"custom","label":"","place":{"name":"A","latitude":37.5,"longitude":127}}`},
		{"outside_seoul_returns_400", `{"kind":"custom","label":"장소","place":{"name":"A","latitude":35.1,"longitude":129}}`},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			token, _ := login(t, h, pool, "")
			if rr, out := do(t, h, http.MethodPost, "/users/me/favorites", tc.body, token); rr.Code != http.StatusBadRequest {
				t.Fatalf("code=%d body=%v, want 400", rr.Code, out)
			}
		})
	}
	// 인증을 지난 뒤 탈퇴가 끝나면 저장은 사용자 행 잠금을 기다렸다가 탈퇴한 사용자로 판정해야 한다.
	t.Run("account_deleted_while_waiting_saves_nothing", func(t *testing.T) {
		token, userID := login(t, h, pool, "")
		tx := beginAccountDeletion(t, pool, userID)
		done := make(chan int, 1)
		go func() {
			rr, _ := do(t, h, http.MethodPost, "/users/me/favorites", favoriteCustom, token)
			done <- rr.Code
		}()
		time.Sleep(200 * time.Millisecond)
		if len(done) != 0 {
			t.Fatalf("탈퇴 잠금을 기다리지 않고 끝났다: code=%d", <-done)
		}
		if err := tx.Commit(context.Background()); err != nil {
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
	})
}

func TestHandleUpdateFavoritePlace(t *testing.T) {
	s, pool := testServer(t)
	h := s.Router()

	t.Run("update_overwrites_place", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		id := createFavorite(t, h, token, favoriteHome)
		updated := `{"kind":"custom","label":"부모님댁","place":{"name":"부모님댁","latitude":37.4979,"longitude":127.0276}}`
		rr, out := do(t, h, http.MethodPut, "/users/me/favorites/"+id, updated, token)
		if rr.Code != http.StatusOK || out["label"] != "부모님댁" || out["kind"] != "custom" {
			t.Fatalf("code=%d body=%v, want 200 custom 부모님댁", rr.Code, out)
		}
	})
}

func TestHandleDeleteFavoritePlace(t *testing.T) {
	s, pool := testServer(t)
	h := s.Router()

	t.Run("delete_removes_place", func(t *testing.T) {
		token, _ := login(t, h, pool, "")
		id := createFavorite(t, h, token, favoriteHome)
		if rr, out := do(t, h, http.MethodDelete, "/users/me/favorites/"+id, "", token); rr.Code != http.StatusNoContent {
			t.Fatalf("code=%d body=%v, want 204", rr.Code, out)
		}
		if list := listFavorites(t, h, token); len(list) != 0 {
			t.Fatalf("목록=%v, want 빈 목록", list)
		}
	})
}
