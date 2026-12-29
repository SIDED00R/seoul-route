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
	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/db"
	"github.com/SIDED00R/seoul-route/backend/internal/fastexit"
	"github.com/SIDED00R/seoul-route/backend/internal/gbfs"
	"github.com/SIDED00R/seoul-route/backend/internal/groundpressure"
	"github.com/SIDED00R/seoul-route/backend/internal/headway"
	"github.com/SIDED00R/seoul-route/backend/internal/httpapi"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/popularplaces"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
	"github.com/SIDED00R/seoul-route/backend/internal/routestyle"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
	"github.com/SIDED00R/seoul-route/backend/internal/speed"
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
	subway := newSubwayClient(settings, log)
	planner := newPlanner(settings, otpClient, subway, log)
	go loadStations(ctx, otpClient, planner, log)
	apiServer.Planner = planner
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
		if count, err := speed.CloseStaleTrips(ctx, pool, speed.PriorSpeedMetersPerSecond, time.Now()); err != nil {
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

// newPlanner 는 경로 계산기를 만들고 있는 데이터 파일만 붙인다. 파일이 없으면 그 표시·보정만 빠진다.
func newPlanner(settings config.Config, otpClient *otp.Client, subway *realtime.SubwayClient,
	log *slog.Logger) *route.Planner {
	planner := &route.Planner{OTP: otpClient, CrossingSeconds: crossing.ExpectedWaitSeconds}
	if index, err := crossing.Load(settings.CrossingsCSV); err != nil {
		log.Warn("crossing wait disabled", "path", settings.CrossingsCSV, "err", err)
	} else {
		planner.Crossings = index
		log.Info("crossings loaded", "n", index.Len(), "wait_seconds", crossing.ExpectedWaitSeconds)
	}
	// 버스 배차간격(앱 "배차 약 N분")은 생성 GTFS 의 frequencies.txt 에서 읽는다.
	if headways, err := headway.Load(settings.GTFSZip); err != nil {
		log.Warn("headways disabled", "path", settings.GTFSZip, "err", err)
	} else {
		planner.HeadwaySeconds = headways
		log.Info("headways loaded", "routes", len(headways))
	}
	// 노선 색도 같은 zip 의 routes.txt 에서 읽는다.
	if styles, err := routestyle.Load(settings.GTFSZip); err != nil {
		log.Warn("route colors disabled", "path", settings.GTFSZip, "err", err)
	} else {
		planner.RouteStyles = styles
		log.Info("route colors loaded", "routes", len(styles))
	}
	// 지하철 하차역의 설비 앞 칸(cmd/fastexit 이 받아 둔 파일).
	if fastExits, err := fastexit.Load(settings.FastExitJSON, settings.EscalatorJSON); err != nil {
		log.Warn("fast exit disabled", "path", settings.FastExitJSON, "err", err)
	} else {
		planner.FastExits = fastExits
		log.Info("fast exits loaded", "stations", fastExits.Len())
	}
	setRailPatterns(planner, settings, log)
	setRealtime(planner, settings, subway, log)
	return planner
}

// setRailPatterns 는 열차가 서는 역의 순서와 승강장 번호(otp/rail_patterns.py 산출), 그 순서로 방면을 가리는 빠른 환승
// 자료(otp/fetch_fast_transfers.py 산출)를 붙인다.
func setRailPatterns(planner *route.Planner, settings config.Config, log *slog.Logger) {
	if patterns, err := railpattern.Load(settings.RailPatternsJSON); err != nil {
		log.Warn("rail patterns disabled", "path", settings.RailPatternsJSON, "err", err)
		planner.RailPatterns = &railpattern.Index{}
	} else {
		planner.RailPatterns = patterns
		log.Info("rail patterns loaded", "trips", patterns.Len())
	}
	if transfers, err := fastexit.LoadTransfers(settings.FastTransferJSON, planner.RailPatterns); err != nil {
		log.Warn("fast transfer disabled", "path", settings.FastTransferJSON, "err", err)
	} else {
		planner.FastTransfers = transfers
		log.Info("fast transfers loaded", "stations", transfers.Len())
	}
}

// realtimeTimeout 은 실시간 도착정보나 날씨 기압 요청 하나의 상한이다.
const realtimeTimeout = 5 * time.Second

// newSubwayClient 는 지하철 실시간 도착정보 클라이언트다. 키가 없으면 nil.
func newSubwayClient(settings config.Config, log *slog.Logger) *realtime.SubwayClient {
	if settings.SubwayRealtimeKey == "" {
		log.Warn("subway realtime disabled", "reason", "SEOUL_SUBWAY_REALTIME_KEY 없음")
		return nil
	}
	return &realtime.SubwayClient{Key: settings.SubwayRealtimeKey, HTTP: &http.Client{Timeout: realtimeTimeout}}
}

// setRealtime 은 첫 탑승 실시간 보정을 키가 있는 수단만 켠다.
func setRealtime(planner *route.Planner, settings config.Config, subway *realtime.SubwayClient, log *slog.Logger) {
	corrector := &realtime.Corrector{Subway: subway, Patterns: planner.RailPatterns, Log: log}
	if settings.BusArrivalKey != "" {
		busHTTP := &http.Client{Timeout: realtimeTimeout}
		corrector.Bus = &realtime.BusClient{Key: settings.BusArrivalKey, HTTP: busHTTP,
			Gyeonggi: &realtime.GyeonggiBusClient{Key: settings.BusArrivalKey, HTTP: busHTTP}}
	} else {
		log.Warn("bus realtime disabled", "reason", "DATA_GO_KR_KEY 없음")
	}
	if corrector.Bus != nil || corrector.Subway != nil {
		planner.Realtime = corrector
	}
}

// loadStations 는 부모역 목록을 OTP 에서 한 번 받는다. 될 때까지 30초마다 재시도하고, 그동안은 앵커링 없이(좌표로) 동작한다.
func loadStations(ctx context.Context, otpClient *otp.Client, planner *route.Planner, log *slog.Logger) {
	for {
		stations, err := otpClient.Stations(ctx)
		if err == nil {
			planner.SetStations(stations)
			log.Info("stations loaded", "n", len(stations))
			return
		}
		log.Warn("stations load failed, retrying in 30s", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

// setPlaceSources 는 장소 검색·지도·따릉이처럼 키나 파일이 있어야 켜지는 것을 붙인다.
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
		log.Info("shops loaded", "n", shopIndex.Len())
	}
	// 입력 중인 검색어를 완성할 알려진 장소 이름.
	if popularIndex, err := popularplaces.Load(settings.PopularPlacesCSV); err != nil {
		log.Warn("place name completion disabled", "path", settings.PopularPlacesCSV, "err", err)
	} else {
		apiServer.PopularPlaces = popularIndex
		log.Info("popular places loaded", "n", popularIndex.Len())
	}
	if settings.VWorldKey == "" {
		log.Warn("map tiles disabled", "reason", "VWORLD_API_KEY 없음")
	}
	if settings.SeoulOpenAPIKey != "" {
		poller := gbfs.NewPoller(settings.SeoulOpenAPIKey, log)
		go poller.Run(ctx)
		apiServer.GBFS = &gbfs.Handler{Poller: poller, BaseURL: settings.PublicURL + "/gbfs"}
		planner.Bikes = poller // 따릉이 구간에 남은 대수를 붙인다
	} else {
		log.Warn("gbfs disabled", "reason", "SEOUL_OPENAPI_KEY 없음")
	}
}
