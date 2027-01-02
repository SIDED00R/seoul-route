// api: seoul-route 백엔드 서버. 설정은 .env/환경변수(internal/config).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SIDED00R/seoul-route/backend/internal/auth"
	"github.com/SIDED00R/seoul-route/backend/internal/config"
	"github.com/SIDED00R/seoul-route/backend/internal/db"
	"github.com/SIDED00R/seoul-route/backend/internal/gbfs"
	"github.com/SIDED00R/seoul-route/backend/internal/groundpressure"
	"github.com/SIDED00R/seoul-route/backend/internal/httpapi"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/popularplaces"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
	"github.com/SIDED00R/seoul-route/backend/internal/speed"
	"github.com/SIDED00R/seoul-route/backend/internal/subwaynotice"
	"github.com/SIDED00R/seoul-route/backend/internal/surfacetrack"
)

// version 은 빌드한 git 커밋(Dockerfile 의 -X main.version). /health 로 나가 배포 스모크가 체크아웃과 대조한다.
var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	settings, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, settings.DatabaseURL)
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	applied, err := db.Migrate(ctx, pool)
	if err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}
	log.Info("migrate", "applied", applied)
	go cleanHourly(ctx, pool, log)
	if err := serve(ctx, newServer(ctx, pool, settings, log), settings, log); err != nil {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}

func newServer(ctx context.Context, pool *pgxpool.Pool, settings config.Config, log *slog.Logger) *httpapi.Server {
	apiServer := &httpapi.Server{
		DB: pool, JWT: auth.NewJWT(settings.JWTSecret), OTPURL: settings.OTPURL, Log: log, Version: version,
		KakaoKey: settings.KakaoRESTKey, VWorldKey: settings.VWorldKey,
	}
	setGoogleLogin(apiServer, settings, log)
	apiServer.HTTP = &http.Client{Timeout: 30 * time.Second, Transport: newPlaceTransport()}
	otpClient := &otp.Client{URL: settings.OTPURL, HTTP: &http.Client{Timeout: httpapi.PlanTimeout}}
	// 경로 검색과 안내가 같은 클라이언트를 써야 도착정보 캐시를 나눠 쓴다.
	bus, subway := newBusClient(settings, log), newSubwayClient(settings, log)
	planner := newPlanner(settings, otpClient, bus, subway, log)
	apiServer.Planner = planner
	apiServer.Bus = bus
	if subway != nil {
		apiServer.ArrivalBoard = &realtime.ArrivalBoard{Subway: subway, Patterns: planner.RailPatterns}
	}
	apiServer.GroundPressure = &groundpressure.Estimator{HTTP: &http.Client{Timeout: realtimeTimeout}}
	if tracks, err := surfacetrack.Load(settings.RailWaysCSV); err != nil {
		log.Warn("surface tracks disabled", "path", settings.RailWaysCSV, "err", err)
	} else {
		apiServer.SurfaceTracks = tracks
		log.Info("surface tracks loaded", "segments", tracks.Len())
	}
	setPlaceSources(ctx, apiServer, planner, settings, log)
	go func() { // planner 의 필드를 모두 채운 뒤에 시작한다. keepWarm 이 그 필드를 읽는다
		loadStations(ctx, otpClient, planner, log)
		keepWarm(ctx, planner, log)
	}()
	return apiServer
}

// newPlaceTransport 는 장소 검색 한 번이 카카오에 동시에 보내는 요청(본 검색, 역, 완성한 장소)의 연결을 닫지 않고 다시 쓴다.
// 기본값은 호스트마다 2개만 남긴다.
func newPlaceTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 10
	return transport
}

// serve 는 ctx 가 끝날 때까지 요청을 받는다. 정상 종료면 nil 이다.
func serve(ctx context.Context, apiServer *httpapi.Server, settings config.Config, log *slog.Logger) error {
	// ReadTimeout 은 본문까지 포함한 요청 전체 읽기 상한.
	// IdleTimeout 을 안 주면 keep-alive 유휴 연결도 ReadTimeout 에 닫힌다.
	httpServer := &http.Server{
		Addr: ":" + settings.Port, Handler: apiServer.Router(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
	}
	shutdown := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		shutdown <- httpServer.Shutdown(shutdownCtx)
	}()
	log.Info("listen", "addr", httpServer.Addr, "otp", settings.OTPURL)
	if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	// ListenAndServe 는 Shutdown 이 시작되면 바로 돌아온다. 처리 중인 요청이 끝날 때까지 기다린다.
	return <-shutdown
}

// cleanHourly 는 보관 기간이 지난 원본 궤적 삭제와 오래 조용한 trip 마감을 기동 직후 한 번, 이후 1시간마다 한다.
func cleanHourly(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) {
	for {
		if count, err := speed.PurgeOldTraces(ctx, pool, time.Now()); err != nil {
			log.Warn("trace purge", "err", err)
		} else if count > 0 {
			log.Info("trace purge", "deleted", count)
		}
		if count, err := speed.CloseStaleTrips(ctx, pool, time.Now()); err != nil {
			log.Warn("stale trip close", "err", err)
		} else if count > 0 {
			log.Info("stale trip close", "closed", count)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}

func setGoogleLogin(apiServer *httpapi.Server, settings config.Config, log *slog.Logger) {
	if verifier, err := auth.NewGoogleVerifier(settings.GoogleOAuthClientID); err == nil {
		apiServer.Google = verifier
		apiServer.GoogleClientID = settings.GoogleOAuthClientID
	} else {
		log.Warn("google login disabled", "reason", err.Error())
	}
	apiServer.Allowed = auth.ParseEmailAllowlist(settings.AuthAllowedEmails)
	if apiServer.Google != nil && apiServer.Allowed.Empty() {
		log.Warn("google login open to any account", "reason", "AUTH_ALLOWED_EMAILS 없음")
	}
}

// setPlaceSources 는 장소 검색·지도·따릉이·지하철 공지처럼 키나 파일이 있어야 켜지는 것을 붙인다.
func setPlaceSources(ctx context.Context, apiServer *httpapi.Server, planner *route.Planner, settings config.Config,
	log *slog.Logger) {
	if settings.KakaoRESTKey == "" {
		log.Warn("places search disabled", "reason", "KAKAO_REST_API_KEY 없음")
	}
	// 장소 검색의 부분 일치용 상가 목록.
	if shopIndex, err := shops.Load(settings.ShopsCSV); err != nil {
		log.Warn("shop substring search disabled", "path", settings.ShopsCSV, "err", err)
	} else {
		apiServer.Shops = shopIndex
		log.Info("shops loaded", "count", shopIndex.Len())
	}
	// 입력 중인 검색어를 완성할 알려진 장소 이름.
	if popularIndex, err := popularplaces.Load(settings.PopularPlacesCSV); err != nil {
		log.Warn("place name completion disabled", "path", settings.PopularPlacesCSV, "err", err)
	} else {
		apiServer.PopularPlaces = popularIndex
		log.Info("popular places loaded", "count", popularIndex.Len())
	}
	if settings.VWorldKey == "" {
		log.Warn("map tiles disabled", "reason", "VWORLD_API_KEY 없음")
	}
	if settings.SeoulOpenAPIKey != "" {
		poller := gbfs.NewPoller(settings.SeoulOpenAPIKey, log)
		go poller.Run(ctx)
		apiServer.GBFS = &gbfs.Handler{Poller: poller, BaseURL: settings.PublicURL + "/gbfs"}
		planner.Bikes = poller // 따릉이 구간에 남은 대수를 붙인다
		notices := subwaynotice.NewPoller(settings.SeoulOpenAPIKey, log)
		go notices.Run(ctx)
		planner.Notices = notices
	} else {
		log.Warn("gbfs and subway notices disabled", "reason", "SEOUL_OPENAPI_KEY 없음")
	}
}
