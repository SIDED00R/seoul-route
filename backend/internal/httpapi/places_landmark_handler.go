package httpapi

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/expirycache"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

const (
	// landmarkRadiusMeters: 회전점에서 시설까지의 거리 상한(m). 회전점과 상관없는 시설 이름이 나오면 줄이고,
	// 바로 옆 시설을 놓치면 늘린다.
	landmarkRadiusMeters = 30
	landmarkCacheLimit   = 2048
)

// landmarkPartialTTL: 6개 카테고리 중 일부가 실패(카카오 429·네트워크)한 결과의 캐시 시간. 앱은 구간 진입마다 회전점
// 3곳 × 6콜을 병렬로 보내 버스트 실패가 정상 흐름에서 난다. 1분이면 다음 회전점 조회 때 다시 채워진다.
// 카카오 제한이 길어지면 늘리고, 짧은 실패만 보이면 줄인다.
const landmarkPartialTTL = time.Minute

var landmarkCategories = []string{"SW8", "SC4", "BK9", "PO3", "HP8", "MT1"}

type landmark struct {
	Name           string  `json:"name"`
	Category       string  `json:"category"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	DistanceMeters int     `json:"distance_meters"`
}

type cachedLandmark struct {
	value  *landmark
	failed bool // 6개 카테고리가 전부 실패한 결과(landmarkPartialTTL 동안 502)
}

type landmarkResult struct {
	value *landmark
	ok    bool
}

// handlePlacesLandmark 는 회전점에서 눈에 띄는 시설을 찾는다. 경로 탐색과 분리해 실패해도 안내가 거리 문구로
// 계속될 수 있게 한다. 좌표는 약 10m 격자로 캐시해 인접한 OTP 단계가 카카오를 반복 호출하지 않게 한다.
func (s *Server) handlePlacesLandmark(w http.ResponseWriter, r *http.Request) {
	if s.KakaoKey == "" {
		writeError(w, http.StatusServiceUnavailable, "장소 검색 미설정")
		return
	}
	latitude, errLatitude := strconv.ParseFloat(r.URL.Query().Get("latitude"), 64)
	longitude, errLongitude := strconv.ParseFloat(r.URL.Query().Get("longitude"), 64)
	if errLatitude != nil || errLongitude != nil || math.IsNaN(latitude) || math.IsNaN(longitude) ||
		math.IsInf(latitude, 0) || math.IsInf(longitude, 0) ||
		latitude < route.MinLatitude || latitude > route.MaxLatitude ||
		longitude < route.MinLongitude || longitude > route.MaxLongitude {
		writeError(w, http.StatusBadRequest, "서울·경기·인천 안의 latitude·longitude 가 필요하다")
		return
	}
	key := fmt.Sprintf("%.4f,%.4f", latitude, longitude)
	if s.writeCachedLandmark(w, key) {
		return
	}

	best, succeeded, partial := s.fetchNearestLandmark(r.Context(), latitude, longitude)
	if !succeeded {
		// 요청이 취소돼 실패한 것은 캐시하지 않는다.
		if r.Context().Err() == nil {
			s.cacheLandmarkFailure(key)
		}
		writeError(w, http.StatusBadGateway, "랜드마크 조회 실패")
		return
	}
	// 일부 카테고리가 실패한 결과는 더 가까운 시설을 놓쳤을 수 있으므로 짧게만 캐시한다(landmarkPartialTTL).
	ttl := time.Hour
	if best != nil {
		ttl = 24 * time.Hour
	}
	if partial {
		ttl = landmarkPartialTTL
	}
	s.cacheLandmark(key, best, ttl)
	writeJSON(w, http.StatusOK, map[string]any{"landmark": best})
}

// writeCachedLandmark 는 만료되지 않은 캐시 결과가 있으면 그것으로 응답하고 true 를 돌려준다.
func (s *Server) writeCachedLandmark(w http.ResponseWriter, key string) bool {
	cached, ok := s.landmarkCache().Get(key)
	if !ok {
		return false
	}
	if cached.failed {
		writeError(w, http.StatusBadGateway, "랜드마크 조회 실패")
		return true
	}
	writeJSON(w, http.StatusOK, map[string]any{"landmark": cached.value})
	return true
}

// landmarkCache 는 처음 부를 때 만드는 랜드마크 캐시다(Server 는 구조체 리터럴로 만든다).
func (s *Server) landmarkCache() *expirycache.Cache[cachedLandmark] {
	s.landmarkOnce.Do(func() {
		now := s.Now
		if now == nil {
			now = time.Now
		}
		s.landmarks = expirycache.New[cachedLandmark](landmarkCacheLimit, now)
	})
	return s.landmarks
}

// fetchNearestLandmark 는 카테고리를 한꺼번에 조회해 가장 가까운 시설을 고른다. succeeded 는 한 카테고리라도 답했는지,
// partial 은 실패한 카테고리가 있는지다.
func (s *Server) fetchNearestLandmark(
	ctx context.Context,
	latitude, longitude float64,
) (best *landmark, succeeded, partial bool) {
	results := make(chan landmarkResult, len(landmarkCategories))
	var group sync.WaitGroup
	for _, category := range landmarkCategories {
		group.Add(1)
		go func(category string) {
			defer group.Done()
			results <- s.fetchLandmarkCategory(ctx, category, latitude, longitude)
		}(category)
	}
	group.Wait()
	close(results)
	for result := range results {
		if !result.ok {
			partial = true
			continue
		}
		succeeded = true
		if result.value != nil && (best == nil || result.value.DistanceMeters < best.DistanceMeters) {
			best = result.value
		}
	}
	return best, succeeded, partial
}

func (s *Server) cacheLandmark(key string, value *landmark, ttl time.Duration) {
	s.landmarkCache().Put(key, cachedLandmark{value: value}, ttl)
}

func (s *Server) cacheLandmarkFailure(key string) {
	s.landmarkCache().Put(key, cachedLandmark{failed: true}, landmarkPartialTTL)
}

func (s *Server) fetchLandmarkCategory(
	ctx context.Context,
	category string,
	latitude, longitude float64,
) landmarkResult {
	parameters := url.Values{
		"category_group_code": {category},
		"x":                   {strconv.FormatFloat(longitude, 'f', 7, 64)},
		"y":                   {strconv.FormatFloat(latitude, 'f', 7, 64)},
		"radius":              {strconv.Itoa(landmarkRadiusMeters)},
		"sort":                {"distance"},
		"size":                {"1"},
	}
	var out struct {
		Documents []struct {
			Name     string `json:"place_name"`
			Category string `json:"category_group_name"`
			X        string `json:"x"`
			Y        string `json:"y"`
			Distance string `json:"distance"`
		} `json:"documents"`
	}
	if s.fetchKakao(ctx, "kakao landmark", "/v2/local/search/category.json", parameters, &out) != kakaoOK {
		return landmarkResult{}
	}
	if len(out.Documents) == 0 {
		return landmarkResult{ok: true}
	}
	document := out.Documents[0]
	x, errX := strconv.ParseFloat(document.X, 64)
	y, errY := strconv.ParseFloat(document.Y, 64)
	distanceMeters, errDistance := strconv.Atoi(document.Distance)
	if document.Name == "" || errX != nil || errY != nil || errDistance != nil || distanceMeters > landmarkRadiusMeters {
		return landmarkResult{ok: true}
	}
	return landmarkResult{
		ok: true,
		value: &landmark{
			Name: document.Name, Category: document.Category, Latitude: y, Longitude: x, DistanceMeters: distanceMeters,
		},
	}
}
