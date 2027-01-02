// Package httpapi 는 HTTP 라우팅과 핸들러다. 비즈니스 규칙은 각 핸들러 파일에 둔다.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/auth"
	"github.com/SIDED00R/seoul-route/backend/internal/expirycache"
	"github.com/SIDED00R/seoul-route/backend/internal/groundpressure"
	"github.com/SIDED00R/seoul-route/backend/internal/popularplaces"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
	"github.com/SIDED00R/seoul-route/backend/internal/surfacetrack"
)

const (
	defaultTimeout = 30 * time.Second
	// PlanTimeout: /routes/plan 의 요청 상한. OTP 클라이언트 타임아웃도 이 값 이상이어야 한다(main.go).
	PlanTimeout = 60 * time.Second
)

// tilePattern 은 타일 라우트. 접근 로그가 좌표 대신 이 패턴을 남긴다(logRequests).
const tilePattern = "/tiles/{z}/{x}/{y}.png"

// renewedTokenHeader 는 만료가 다가온 토큰 대신 쓸 새 토큰을 싣는 응답 헤더다. 앱이 받아 저장한 토큰을 바꾼다.
const renewedTokenHeader = "Renewed-Token"

type ctxKey int

const ctxUserID ctxKey = 1

type Server struct {
	DB     *pgxpool.Pool
	JWT    *auth.JWT
	Google auth.GoogleVerifier // nil 이면 /auth/google 은 503
	// Allowed 는 이 서버에 로그인할 수 있는 Google 계정 이메일 목록(AUTH_ALLOWED_EMAILS).
	Allowed auth.EmailAllowlist
	// GoogleClientID 는 /auth/config 로 앱에 내려주는 웹 클라이언트 ID(Google 이 비밀로 보지 않는 값). Google 이 nil 이면 빈 문자열.
	GoogleClientID string
	OTPURL         string
	HTTP           *http.Client
	Log            *slog.Logger
	Version        string // 빌드한 git 커밋. 비면 "dev"

	Planner    *route.Planner
	GBFS       http.Handler // nil 이면 /gbfs/* 은 503
	KakaoKey   string       // 비면 /places/search·/places/reverse·/places/landmark 503
	KakaoBase  string       // 카카오 로컬 API 주소. 비면 kakaoBaseURL(테스트에서만 바꾼다)
	VWorldKey  string       // 비면 /tiles/* 503, /places/reverse 는 VWorld 건물 이름 없이 답한다
	VWorldBase string       // VWorld API 주소. 비면 vworldBaseURL(테스트에서만 바꾼다)
	Shops      *shops.Index // nil 이면 /places/search 는 카카오 결과만 쓴다(부분 일치 없음)
	// PopularPlaces 는 입력 중인 검색어를 완성할 알려진 장소 이름이다. nil 이면 완성하지 않는다.
	PopularPlaces *popularplaces.Index
	// ArrivalBoard 는 역에서 기다리는 동안 보여 줄 다음 열차다. nil 이면 /subway/arrivals 는 503.
	ArrivalBoard *realtime.ArrivalBoard
	// Bus 는 정류장에서 기다리는 동안 보여 줄 다음 버스를 묻는 곳이다. nil 이면 /bus/arrivals 는 503.
	Bus *realtime.BusClient
	// GroundPressure 는 지하에서 안내를 처음 켠 앱이 지상 기준으로 쓸 기압이다.
	GroundPressure *groundpressure.Estimator
	// SurfaceTracks 는 앱이 지상 열차를 탔는지 판정할 때 견주는 선로다. nil 이면 /subway/surface-track 은 503.
	SurfaceTracks *surfacetrack.Index
	// Now 는 랜드마크 캐시가 쓰는 현재 시각이다. 비면 time.Now(테스트에서만 바꾼다)
	Now func() time.Time

	landmarkOnce sync.Once
	landmarks    *expirycache.Cache[cachedLandmark]
}

func (s *Server) Router() http.Handler {
	router := chi.NewRouter()
	// Recoverer 가 logRequests 안쪽이어야 panic 난 요청도 상태 500 으로 접근 로그에 남는다.
	router.Use(middleware.RequestID, s.logRequests, middleware.Recoverer)
	// chi Timeout 은 부모 컨텍스트 데드라인을 늘릴 수 없으므로 전역에 걸지 않고 라우트별로 건다.
	short := middleware.Timeout(defaultTimeout)
	router.With(short).Get("/health", s.handleHealth)
	router.With(short).Get("/auth/config", s.handleAuthConfig)
	router.With(short).Post("/auth/google", s.handleAuthGoogle)
	router.With(short).Get("/gbfs/*", s.handleGBFS)
	router.Group(func(router chi.Router) {
		router.Use(s.requireAuth)
		router.With(short).Get("/users/me", s.handleGetMe)
		router.With(short).Delete("/users/me", s.handleDeleteMe)
		router.With(short).Get("/users/me/speed", s.handleGetSpeed)
		// 안내 궤적: trip 발급 → 샘플 배치 업로드(멱등) → 종료(속도 학습). trips_handler.go
		router.With(short).Post("/trips", s.handleStartTrip)
		router.With(short).Post("/trips/{id}/traces", s.handleUploadTraces)
		router.With(short).Post("/trips/{id}/end", s.handleEndTrip)
		router.With(short).Get("/places/search", s.handlePlacesSearch)
		router.With(short).Get("/places/reverse", s.handlePlacesReverse)
		router.With(short).Get("/places/landmark", s.handlePlacesLandmark)
		router.With(short).Get("/bus/arrivals", s.handleBusArrivals)
		router.With(short).Get("/subway/arrivals", s.handleSubwayArrivals)
		router.With(short).Get("/subway/ground-pressure", s.handleSubwayGroundPressure)
		router.With(short).Get("/subway/nearest-station", s.handleSubwayNearestStation)
		router.With(short).Post("/subway/surface-track", s.handleSubwaySurfaceTrack)
		router.With(short).Get(tilePattern, s.handleTile)
		router.With(short).Get("/users/me/favorites", s.handleGetFavoritePlaces)
		router.With(short).Post("/users/me/favorites", s.handleCreateFavoritePlace)
		router.With(short).Put("/users/me/favorites/{id}", s.handleUpdateFavoritePlace)
		router.With(short).Delete("/users/me/favorites/{id}", s.handleDeleteFavoritePlace)
		router.With(middleware.Timeout(PlanTimeout)).Post("/routes/plan", s.handlePlan)
		// 최근 목적지: 앱이 경로를 열어 볼 때 저장하고 홈의 "최근 목적지" 목록이 읽는다. recent_routes_handler.go
		router.With(short).Get("/routes/recent", s.handleGetRecentRoutes)
		router.With(short).Post("/routes/recent", s.handleSaveRecentRoute)
		router.With(short).Delete("/routes/recent", s.handleDeleteRecentRoutes)
	})
	return router
}

func (s *Server) handleGBFS(w http.ResponseWriter, r *http.Request) {
	if s.GBFS == nil {
		writeError(w, http.StatusServiceUnavailable, "GBFS 미설정")
		return
	}
	s.GBFS.ServeHTTP(w, r)
}

// requireAuth 는 Bearer JWT 를 검증하고, 탈퇴한 사용자는 거부한다. 만료가 다가온 토큰에는 새 토큰을 응답 헤더로 준다.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization := r.Header.Get("Authorization")
		if !strings.HasPrefix(authorization, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "Bearer 토큰 필요")
			return
		}
		userID, expiresAt, err := s.JWT.Verify(strings.TrimPrefix(authorization, "Bearer "))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "토큰 무효")
			return
		}
		var deleted bool
		err = s.DB.QueryRow(r.Context(),
			`SELECT deleted_at IS NOT NULL FROM users WHERE id = $1`, userID).Scan(&deleted)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && deleted {
			writeError(w, http.StatusUnauthorized, "사용자 없음")
			return
		}
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				s.Log.Error("auth user lookup", "err", err)
			}
			writeError(w, http.StatusServiceUnavailable, "사용자 확인 실패")
			return
		}
		renewed, err := s.JWT.Renew(userID, expiresAt)
		if err != nil {
			s.Log.Error("token renewal", "err", err)
		} else if renewed != "" {
			w.Header().Set(renewedTokenHeader, renewed)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxUserID, userID)))
	})
}

func userIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxUserID).(string)
	return id
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(wrapped, r)
		// 쿼리스트링은 기록하지 않는다. 타일 경로는 좌표가 위치 정보라 라우트 패턴으로 남기고,
		// 나머지(라우트가 없는 404·405 포함)는 요청 경로를 남긴다.
		path := r.URL.Path
		if pattern := chi.RouteContext(r.Context()).RoutePattern(); pattern == tilePattern {
			path = pattern
		}
		s.Log.Info("http", "method", r.Method, "path", path, "status", wrapped.Status(),
			"elapsed_milliseconds", time.Since(start).Milliseconds(), "request_id", middleware.GetReqID(r.Context()))
	})
}

// readServiceAreaPoint 는 쿼리의 latitude·longitude 를 읽는다. 숫자가 아니거나 서비스 지역 밖이면 400 을 쓰고 ok 가 false 다.
func readServiceAreaPoint(w http.ResponseWriter, r *http.Request) (latitude, longitude float64, ok bool) {
	latitude, errLatitude := strconv.ParseFloat(r.URL.Query().Get("latitude"), 64)
	longitude, errLongitude := strconv.ParseFloat(r.URL.Query().Get("longitude"), 64)
	if errLatitude != nil || errLongitude != nil || !route.InServiceArea(latitude, longitude) {
		writeError(w, http.StatusBadRequest, "서울·경기·인천 안의 latitude·longitude 가 필요하다")
		return 0, 0, false
	}
	return latitude, longitude, true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value) // 상태를 이미 보내 되돌릴 수 없고, 실패는 대개 앱이 연결을 끊은 것이다
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
