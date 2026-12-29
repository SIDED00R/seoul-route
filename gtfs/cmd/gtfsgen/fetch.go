package main

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// fetch 는 캐시에 없는 노선 목록·정류장·노선 경로를 받는다. 하루 한도를 넘긴 조회는 노선마다 HTTP 401 로 실패하고 나머지는
// 계속 받으며, 게이트웨이 한도 오류(ErrQuota)면 그 자리에서 멈춘다. 하나라도 못 받았으면 오류로 끝난다.
func fetch(client *seoulbus.Client) error {
	routes, err := client.AllRoutes()
	if err != nil {
		return err
	}
	done := 0
	for _, route := range routes {
		if client.Cached("stops_" + route.ID + ".json") {
			done++
		}
	}
	fmt.Printf("노선 %d개, 정류장 캐시 %d개 보유\n", len(routes), done)
	failedStops, err := fetchEach(routes, "정류장", func(id string) error { _, err := client.StopsByRoute(id); return err })
	if err != nil {
		return err
	}
	failedPaths, err := fetchEach(routes, "경로", func(id string) error { _, err := client.RoutePath(id); return err })
	if err != nil {
		return err
	}
	if failedStops+failedPaths > 0 {
		return fmt.Errorf("정류장 %d개, 경로 %d개를 받지 못함. 내일 다시 fetch 하면 이어서 받는다", failedStops, failedPaths)
	}
	fmt.Println("fetch 완료")
	return nil
}

// fetchEach 는 노선마다 call 로 label(정류장·경로)을 받고 받지 못한 노선 수를 돌려준다.
func fetchEach(routes []seoulbus.Route, label string, call func(id string) error) (failed int, err error) {
	start := time.Now()
	for i, route := range routes {
		if err := call(route.ID); err != nil {
			if errors.Is(err, seoulbus.ErrQuota) {
				fmt.Printf("한도 도달: %s %d/%d 노선 캐시됨. 내일 다시 fetch 하면 이어서 받는다.\n", label, i-failed, len(routes))
				return failed, err
			}
			fmt.Printf("  %s(%s) %s: %v\n", route.Name, route.ID, label, err)
			failed++
		}
		if (i+1)%100 == 0 {
			fmt.Printf("  %s %d/%d (%s)\n", label, i+1, len(routes), time.Since(start).Round(time.Second))
		}
	}
	return failed, nil
}

func readEnvironmentFileKey(path, name string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf(".env 없음: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, name+"=") {
			value := strings.TrimSpace(strings.TrimPrefix(line, name+"="))
			if strings.Contains(value, "%") { // 공공데이터포털 Encoding 키면 디코딩해 url.Values 인코딩에 맡긴다
				if decoded, err := url.QueryUnescape(value); err == nil {
					value = decoded
				}
			}
			if value == "" {
				return "", fmt.Errorf("%s 가 비어 있다", name)
			}
			return value, nil
		}
	}
	return "", fmt.Errorf("%s 가 .env 에 없다", name)
}
