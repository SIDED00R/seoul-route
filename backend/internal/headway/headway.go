// Package headway 는 생성 GTFS zip 의 frequencies.txt 에서 노선별 배차간격을 읽는다.
// 버스 배차 표시는 이 표를 사용하고, 지하철은 OTP의 앞뒤 열차 시각을 사용한다.
package headway

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/gtfszip"
)

// Load 는 route_id → 배차간격(초)을 돌려준다. 한 노선에 여러 행이면 가장 짧은 값(가장 잦은 배차)을 쓴다.
func Load(zipPath string) (map[string]int, error) {
	zipReader, err := gtfszip.Open(zipPath)
	if err != nil {
		return nil, err
	}
	defer zipReader.Close()
	trips, found, err := zipReader.Rows("trips.txt")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("trips.txt 없음")
	}
	tripRoute := map[string]string{}
	for _, row := range trips {
		tripRoute[row["trip_id"]] = row["route_id"]
	}
	frequencies, found, err := zipReader.Rows("frequencies.txt")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("frequencies.txt 없음")
	}
	out := map[string]int{}
	for _, row := range frequencies {
		route, ok := tripRoute[row["trip_id"]]
		if !ok {
			continue
		}
		seconds, err := strconv.Atoi(strings.TrimSpace(row["headway_secs"]))
		if err != nil || seconds <= 0 {
			continue // 배차간격이 없는 노선은 화면에 간격만 보이지 않는다
		}
		if current, ok := out[route]; !ok || seconds < current {
			out[route] = seconds
		}
	}
	return out, nil
}
