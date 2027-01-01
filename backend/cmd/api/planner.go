package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/config"
	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/fastexit"
	"github.com/SIDED00R/seoul-route/backend/internal/headway"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
	"github.com/SIDED00R/seoul-route/backend/internal/routestyle"
)

// newPlanner 는 경로 계산기를 만들고 있는 데이터 파일만 붙인다. 파일이 없으면 그 표시·보정만 빠진다.
func newPlanner(settings config.Config, otpClient *otp.Client, bus *realtime.BusClient, subway *realtime.SubwayClient,
	log *slog.Logger) *route.Planner {
	planner := &route.Planner{OTP: otpClient, CrossingSeconds: crossing.ExpectedWaitSeconds}
	if index, err := crossing.Load(settings.CrossingsCSV); err != nil {
		log.Warn("crossing wait disabled", "path", settings.CrossingsCSV, "err", err)
	} else {
		planner.Crossings = index
		log.Info("crossings loaded", "count", index.Len(), "wait_seconds", crossing.ExpectedWaitSeconds)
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
	// 역 안 환승에 걸리는 시간도 같은 zip 의 transfers.txt 에서 읽는다.
	if transfers, err := otp.LoadTransferTimes(settings.GTFSZip); err != nil {
		log.Warn("transfer times disabled", "path", settings.GTFSZip, "err", err)
	} else {
		otpClient.TransferTimes, planner.TransferTimes = transfers, transfers
		log.Info("transfer times loaded", "transfers", len(transfers))
	}
	// 지하철 하차역의 설비 앞 칸(cmd/fastexit 이 받아 둔 파일).
	if fastExits, err := fastexit.Load(settings.FastExitJSON, settings.EscalatorJSON); err != nil {
		log.Warn("fast exit disabled", "path", settings.FastExitJSON, "err", err)
	} else {
		planner.FastExits = fastExits
		log.Info("fast exits loaded", "stations", fastExits.Len())
	}
	setRailPatterns(planner, settings, log)
	setRealtime(planner, bus, subway, log)
	return planner
}

// setRailPatterns 는 열차가 서는 역의 순서와 승강장 번호(otp/rail/rail_patterns.py 산출), 그 순서로 방면을 가리는
// 빠른 환승 자료(otp/rail/fetch_fast_transfers.py 산출)를 붙인다.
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

// newBusClient 는 버스 실시간 도착정보 클라이언트다. 키가 없으면 nil.
func newBusClient(settings config.Config, log *slog.Logger) *realtime.BusClient {
	if settings.BusArrivalKey == "" {
		log.Warn("bus realtime disabled", "reason", "DATA_GO_KR_KEY 없음")
		return nil
	}
	busHTTP := &http.Client{Timeout: realtimeTimeout}
	return &realtime.BusClient{Key: settings.BusArrivalKey, HTTP: busHTTP,
		Gyeonggi: &realtime.GyeonggiBusClient{Key: settings.BusArrivalKey, HTTP: busHTTP}}
}

// setRealtime 은 첫 탑승 실시간 보정을 키가 있는 수단만 켠다.
func setRealtime(planner *route.Planner, bus *realtime.BusClient, subway *realtime.SubwayClient, log *slog.Logger) {
	if bus != nil || subway != nil {
		planner.Realtime = &realtime.Corrector{Bus: bus, Subway: subway, Patterns: planner.RailPatterns, Log: log}
	}
}

// loadStations 는 부모역 목록을 OTP 에서 한 번 받는다. 될 때까지 30초마다 재시도하고, 그동안은 앵커링 없이(좌표로) 동작한다.
func loadStations(ctx context.Context, otpClient *otp.Client, planner *route.Planner, log *slog.Logger) {
	for {
		stations, err := otpClient.Stations(ctx)
		if err == nil {
			planner.SetStations(stations)
			log.Info("stations loaded", "count", len(stations))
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
