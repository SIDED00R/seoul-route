package build

import (
	"math"
	"regexp"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

// 출입구↔승강장 통로 거리 모델(이슈 #188). 승강장 정류장 좌표는 승강장 한쪽 끝에 있기도 해서(길음: 남쪽 끝) 그 좌표에서
// 잰 직선거리는 반대쪽 출구를 200m 안팎 멀게 잡는다. 통로 거리 = max(0, 출입구~승강장 중심 직선 − 반길이) + 평균 걷기다.
//   - 승강장 중심: 승강장이 하나뿐인 역에서 같은 이름(공백·괄호·끝 "역" 뺌) OSM 역 노드(otp/data/subway-stations.csv) 중
//     승강장 좌표에서 가장 가까운 것이 platformCenterMatchMeters 안에 있고 그 역 출입구들까지 평균 거리가 승강장 좌표보다
//     짧으면 그 노드, 아니면 승강장 좌표. 환승역은 노드가 단지 전체에 하나인 곳이 많아(고속터미널 7호선 승강장에서
//     188m) 다른 노선 승강장을 중심으로 잡고, 출입구에서 먼 노드(개화산: 출입구 평균 67m → 노드 197m)는 잘못 찍힌
//     노드다. platformCenterMatchMeters 200m 는 길음(47m)·청담(191m)처럼 승강장 좌표가 승강장 끝이나 밖에 있는 역을 담는
//     값이다.
//   - 반길이: 중전철 platformHalfMeters 120m(1~4호선 10량 승강장 약 200m 의 반 + 끝 계단·통로 여유 20m), 경전철
//     lightPlatformHalfMeters 40m(2~3량 승강장 약 40m 의 반 + 20m). 그 안의 출구는 승강장 위 위치로 구분하지 않는다.
//   - 평균 걷기: platformAlongMeters 82m·lightPlatformAlongMeters 34m 는 운영 GTFS 의 출입구↔승강장 쌍
//     평균 통로 거리가 직선 모델과 같아지는 값이다. 출구 사이 쏠림만 바꾸고 노선 종류별 평균 진입·이탈 시간은 그대로 둔다.
//     OSM 출입구·역 노드를 다시 뽑으면 빌드 보고서의 직선·모델 평균이 어긋나므로 다시 맞추고, 궤적이 모이면 재보정한다.
const (
	platformCenterMatchMeters = 200.0
	platformHalfMeters        = 120.0
	platformAlongMeters       = 82.0
	lightPlatformHalfMeters   = 40.0
	lightPlatformAlongMeters  = 34.0
)

// lightRailLines 는 2~3량 경전철 노선(생성 GTFS route_short_name — 파일럿 이름 그대로).
var lightRailLines = map[string]bool{
	"김포도시철도": true, "신림선": true, "우이신설경전철": true, "의정부경전철": true, "인천2호선": true,
}

var stationNameNoise = regexp.MustCompile(`\(.*?\)|\s`)

// stationKey 는 역 이름 비교 키. 괄호 안·공백을 지우고 끝의 "역"을 뗀다.
func stationKey(name string) string {
	return strings.TrimSuffix(stationNameNoise.ReplaceAllString(name, ""), "역")
}

// lightRailStops 는 경전철 노선 trip 이 서는 승강장 stop_id.
func lightRailStops(subway *ktdb.Subway) map[string]bool {
	lightRoutes := map[string]bool{}
	for _, row := range subway.Routes {
		if lightRailLines[row["route_short_name"]] {
			lightRoutes[row["route_id"]] = true
		}
	}
	lightTrips := map[string]bool{}
	for _, trip := range subway.Trips {
		if lightRoutes[trip["route_id"]] {
			lightTrips[trip["trip_id"]] = true
		}
	}
	out := map[string]bool{}
	for _, stopTime := range subway.StopTimes {
		if lightTrips[stopTime["trip_id"]] {
			out[stopTime["stop_id"]] = true
		}
	}
	return out
}

// platformCenters 는 승강장 stop 마다 출입구 통로 거리를 잴 중심 좌표와, 그중 OSM 역 노드를 쓴 승강장 수를 돌려준다.
// baseOf 는 부모역 id → 역 기준명, matched 는 부모역 id → 붙은 OSM 출입구. 부모역이 없는 stop 은 넣지 않는다.
func platformCenters(stops []ktdb.Row, parentOf, baseOf map[string]string, stations []osm.Station,
	matched map[string][]osm.Entrance) (map[string][2]float64, int) {
	byKey := map[string][]osm.Station{}
	for _, station := range stations {
		if key := stationKey(station.Name); key != "" {
			byKey[key] = append(byKey[key], station)
		}
	}
	platforms := map[string]int{}
	for _, stop := range stops {
		if parent := parentOf[stop["stop_id"]]; parent != "" {
			platforms[parent]++
		}
	}
	out := map[string][2]float64{}
	nodeCenters := 0
	for _, stop := range stops {
		parent := parentOf[stop["stop_id"]]
		if parent == "" {
			continue
		}
		latitude, longitude := parseFloat(stop["stop_lat"]), parseFloat(stop["stop_lon"])
		point := [2]float64{latitude, longitude}
		out[stop["stop_id"]] = point
		if platforms[parent] != 1 || len(matched[parent]) == 0 {
			continue
		}
		node, bestMeters, found := point, platformCenterMatchMeters, false
		for _, station := range byKey[stationKey(baseOf[parent])] {
			if meters := haversineMeters(latitude, longitude, station.Latitude, station.Longitude); meters <= bestMeters {
				node, bestMeters, found = [2]float64{station.Latitude, station.Longitude}, meters, true
			}
		}
		if found && meanDistanceMeters(matched[parent], node) < meanDistanceMeters(matched[parent], point) {
			out[stop["stop_id"]] = node
			nodeCenters++
		}
	}
	return out, nodeCenters
}

// meanDistanceMeters 는 출입구들에서 center 까지 평균 직선거리(m).
func meanDistanceMeters(entrances []osm.Entrance, center [2]float64) float64 {
	sum := 0.0
	for _, entrance := range entrances {
		sum += haversineMeters(entrance.Latitude, entrance.Longitude, center[0], center[1])
	}
	return sum / float64(len(entrances))
}

// entranceWalkMeters 는 출입구(latitude, longitude)에서 중심이 center 인 승강장까지의 통로 거리(m). light 면 경전철 승강장.
func entranceWalkMeters(latitude, longitude float64, center [2]float64, light bool) float64 {
	half, along := platformHalfMeters, platformAlongMeters
	if light {
		half, along = lightPlatformHalfMeters, lightPlatformAlongMeters
	}
	return math.Max(0, haversineMeters(latitude, longitude, center[0], center[1])-half) + along
}
