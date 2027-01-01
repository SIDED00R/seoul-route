package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

// keepWarmInterval 은 미리 찾기를 되풀이하는 간격이다. 초기 제품값이고, 길면 그사이 OTP 메모리가 디스크로 밀려나고 짧으면
// 쓰지 않을 때도 CPU 를 쓴다. 로그 keep warm 의 시간이 평소보다 몇 배 길게 찍히면 줄인다.
const keepWarmInterval = 5 * time.Minute

// keepWarmRetryInterval 은 OTP 가 꺼져 있는 등 미리 찾기가 실패했을 때 다시 하는 간격이다.
const keepWarmRetryInterval = 30 * time.Second

// keepWarmTrips 는 미리 찾는 길이다. 지하철, 버스, 따릉이, 걷기 탐색이 모두 돌도록 먼 길과 걸어갈 만한 길을 섞는다.
var keepWarmTrips = []struct{ origin, destination route.Point }{
	// 사당역에서 노원역
	{route.Point{Latitude: 37.4766, Longitude: 126.9816}, route.Point{Latitude: 37.6555, Longitude: 127.0613}},
	// 시청에서 강남역
	{route.Point{Latitude: 37.5663, Longitude: 126.9779}, route.Point{Latitude: 37.4979, Longitude: 127.0276}},
	// 수원역에서 시청
	{route.Point{Latitude: 37.2660, Longitude: 127.0001}, route.Point{Latitude: 37.5663, Longitude: 126.9779}},
	// 홍대입구역에서 신촌역
	{route.Point{Latitude: 37.5572, Longitude: 126.9245}, route.Point{Latitude: 37.5551, Longitude: 126.9369}},
}

// keepWarm 은 켜진 직후와 keepWarmInterval 마다 경로를 미리 찾아 사용자의 검색이 느려지지 않게 한다. 켜진 직후의 JVM 은 탐색
// 코드를 아직 기계어로 바꾸지 않아 느리고, 오래 쓰지 않은 OTP 메모리는 Windows 가 디스크로 밀어내 다음 검색이 그것을 읽을
// 때까지 기다린다(실측). ctx 취소로 끝난다.
func keepWarm(ctx context.Context, planner *route.Planner, log *slog.Logger) {
	for {
		wait := keepWarmInterval
		started := time.Now()
		if err := searchTrips(ctx, planner); err != nil {
			log.Warn("keep warm", "err", err)
			wait = keepWarmRetryInterval
		} else {
			log.Info("keep warm", "elapsed_milliseconds", time.Since(started).Milliseconds())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// searchTrips 는 keepWarmTrips 를 차례로 찾는다. 경로 없음은 오류가 아니다.
func searchTrips(ctx context.Context, planner *route.Planner) error {
	for _, trip := range keepWarmTrips {
		depart := time.Now() // 출발 시각을 주면 하루 한도가 있는 실시간 도착 API 를 부르지 않는다
		_, err := planner.Plan(ctx, route.PlanRequest{
			Origin: trip.origin, Destination: trip.destination, Depart: &depart,
		})
		if err != nil && !errors.Is(err, otp.ErrNoRoute) {
			return err
		}
	}
	return nil
}
