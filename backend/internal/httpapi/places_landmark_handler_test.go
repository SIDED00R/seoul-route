package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

const landmarkPath = "/places/landmark?latitude=37.5300&longitude=126.8720"

// landmarkRouter 는 카카오 대역 kakao 로 랜드마크를 찾는 새 서버(빈 캐시)와 그 라우터다.
func landmarkRouter(t *testing.T, base *Server, kakao http.HandlerFunc) (*Server, http.Handler) {
	t.Helper()
	upstream := httptest.NewServer(kakao)
	t.Cleanup(upstream.Close)
	server := freshServer(base)
	server.KakaoKey, server.KakaoBase = "k", upstream.URL
	return server, server.Router()
}

func TestHandlePlacesLandmark(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")

	// 카테고리마다 반경 30m 안 가장 가까운 한 곳을 받아, 그중 가장 가까운 시설을 고른다.
	t.Run("nearest_category_result_chosen", func(t *testing.T) {
		_, handler := landmarkRouter(t, base, func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			if query.Get("radius") != "30" || query.Get("sort") != "distance" || query.Get("size") != "1" ||
				query.Get("x") == "" || query.Get("y") == "" {
				t.Errorf("query=%v, want radius 30 sort distance size 1 과 x·y", query)
			}
			switch query.Get("category_group_code") {
			case "BK9":
				io.WriteString(w, `{"documents":[{"place_name":"우리은행 목동점","category_group_name":"은행",`+
					`"x":"126.8721","y":"37.5301","distance":"8"}]}`)
			case "SW8":
				io.WriteString(w, `{"documents":[{"place_name":"오목교역","category_group_name":"지하철역",`+
					`"x":"126.8720","y":"37.5300","distance":"15"}]}`)
			default:
				io.WriteString(w, `{"documents":[]}`)
			}
		})
		recorder, out := do(t, handler, http.MethodGet, landmarkPath, "", token)
		want := map[string]any{"name": "우리은행 목동점", "category": "은행", "latitude": 37.5301, "longitude": 126.8721,
			"distance_meters": float64(8)}
		if recorder.Code != http.StatusOK || !reflect.DeepEqual(out["landmark"], want) {
			t.Fatalf("code=%d landmark=%v, want 200 %v", recorder.Code, out["landmark"], want)
		}
	})
	t.Run("repeat_request_served_from_cache", func(t *testing.T) {
		var calls atomic.Int32
		_, handler := landmarkRouter(t, base, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			io.WriteString(w, `{"documents":[]}`)
		})
		do(t, handler, http.MethodGet, landmarkPath, "", token)
		do(t, handler, http.MethodGet, landmarkPath, "", token)
		if got := calls.Load(); got != 6 {
			t.Fatalf("카카오 호출 %d번, want 6(카테고리 6개 한 번씩)", got)
		}
	})
	// 일부 카테고리가 실패한 결과는 더 가까운 시설을 놓쳤을 수 있어 24시간이 아니라 1분만 캐시하고, 만료 뒤에는 다시 부른다.
	// TTL 은 시계 대역이 없어 서버의 비공개 캐시를 직접 읽고 만료시킨다.
	t.Run("partial_failure_cached_for_one_minute", func(t *testing.T) {
		var calls atomic.Int32
		server, handler := landmarkRouter(t, base, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			switch r.URL.Query().Get("category_group_code") {
			case "BK9":
				w.WriteHeader(http.StatusTooManyRequests) // 은행 카테고리만 순간 제한
			case "MT1":
				io.WriteString(w, `{"documents":[{"place_name":"이마트","category_group_name":"대형마트",`+
					`"x":"126.8720","y":"37.5300","distance":"28"}]}`)
			default:
				io.WriteString(w, `{"documents":[]}`)
			}
		})
		if recorder, out := do(t, handler, http.MethodGet, landmarkPath, "", token); recorder.Code != http.StatusOK {
			t.Fatalf("부분 성공 code=%d body=%v, want 200", recorder.Code, out)
		}
		server.landmarkMu.Lock()
		cached := server.landmarks["37.5300,126.8720"]
		server.landmarkMu.Unlock()
		if remaining := time.Until(cached.expires); remaining > time.Minute || remaining < 50*time.Second {
			t.Fatalf("부분 성공 캐시 남은 시간 %v, want 50초~1분", remaining)
		}
		server.landmarkMu.Lock()
		cached.expires = time.Now().Add(-time.Second)
		server.landmarks["37.5300,126.8720"] = cached
		server.landmarkMu.Unlock()
		do(t, handler, http.MethodGet, landmarkPath, "", token)
		if got := calls.Load(); got != 12 {
			t.Fatalf("만료 뒤 카카오 호출 누계 %d번, want 12", got)
		}
	})
	// 6개 카테고리가 전부 실패하면 502 를 주고 landmarkPartialTTL 동안은 카카오를 다시 부르지 않는다.
	t.Run("total_failure_cached_as_502", func(t *testing.T) {
		var calls atomic.Int32
		_, handler := landmarkRouter(t, base, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusTooManyRequests)
		})
		do(t, handler, http.MethodGet, landmarkPath, "", token)
		recorder, out := do(t, handler, http.MethodGet, landmarkPath, "", token)
		if got := calls.Load(); recorder.Code != http.StatusBadGateway || got != 6 {
			t.Fatalf("code=%d body=%v 카카오 호출 %d번, want 502 6", recorder.Code, out, got)
		}
	})
	// 요청이 취소돼 전부 실패한 것은 상류 실패가 아니므로 실패로 캐시하지 않는다.
	t.Run("canceled_request_not_cached_as_failure", func(t *testing.T) {
		var blocking atomic.Bool
		blocking.Store(true)
		hit := make(chan struct{}, 6)
		_, handler := landmarkRouter(t, base, func(w http.ResponseWriter, r *http.Request) {
			if blocking.Load() {
				hit <- struct{}{}
				<-r.Context().Done()
				return
			}
			io.WriteString(w, `{"documents":[]}`)
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			request := httptest.NewRequest(http.MethodGet, landmarkPath, nil).WithContext(ctx)
			request.Header.Set("Authorization", "Bearer "+token)
			handler.ServeHTTP(httptest.NewRecorder(), request)
		}()
		<-hit
		cancel()
		<-done
		blocking.Store(false)
		if recorder, out := do(t, handler, http.MethodGet, landmarkPath, "", token); recorder.Code != http.StatusOK {
			t.Fatalf("취소 뒤 요청 code=%d body=%v, want 200", recorder.Code, out)
		}
	})
}

// fullLandmarkCache 는 1시간 뒤 만료되는 항목 2048개(landmarkCacheLimit)로 찬 캐시다.
func fullLandmarkCache(now time.Time) map[string]cachedLandmark {
	cache := make(map[string]cachedLandmark)
	for i := 0; i < 2048; i++ {
		cache[fmt.Sprintf("key-%d", i)] = cachedLandmark{expires: now.Add(time.Hour)}
	}
	return cache
}

// 공개 경로로는 2048곳을 채우고 만료를 기다려야 해서 비공개 cacheLandmark 를 직접 부른다.
func TestCacheLandmark(t *testing.T) {
	t.Run("store_drops_expired_entries", func(t *testing.T) {
		server := &Server{landmarks: map[string]cachedLandmark{"expired": {expires: time.Now().Add(-time.Minute)}}}
		server.cacheLandmark("new", nil, time.Hour)
		if _, ok := server.landmarks["expired"]; ok {
			t.Fatalf("캐시=%v, want 만료 항목 없음", server.landmarks)
		}
	})
	t.Run("full_cache_evicts_one_to_stay_at_limit", func(t *testing.T) {
		server := &Server{landmarks: fullLandmarkCache(time.Now())}
		server.cacheLandmark("new", nil, time.Hour)
		if _, ok := server.landmarks["new"]; !ok || len(server.landmarks) != 2048 {
			t.Fatalf("새 항목 있음=%v 캐시 크기=%d, want true 2048", ok, len(server.landmarks))
		}
	})
}
