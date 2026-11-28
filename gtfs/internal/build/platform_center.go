package build

import (
	"math"
	"regexp"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

// 출입구↔승강장 통로 거리 모델(이슈 #188). 승강장 정류장 좌표는 승강장 한쪽 끝에 있기도 해서(길음: 남쪽 끝) 그 좌표에서
// 잰 직선거리는 반대쪽 출구를 200m 안팎 멀게 잡는다. 통로 거리 = max(0, 출입구~승강장 중심 직선 − PlatformHalfM) +
// PlatformAlongM 이다.
//   - 승강장 중심: 승강장이 하나뿐인 역에서 같은 이름(공백·괄호·끝 "역" 뺌) OSM 역 노드(otp/data/subway-stations.csv)가
//     승강장 좌표에서 PlatformCenterMatchM 안에 있고 그 역 출입구들까지 평균 거리가 승강장 좌표보다 짧으면 가장 가까운
//     노드, 아니면 승강장 좌표. 환승역은 노드가 단지 전체에 하나인 곳이 많아(고속터미널 7호선 승강장에서 188m) 다른 노선
//     승강장을 중심으로 잡고, 출입구에서 먼 노드(개화산: 출입구 평균 67m → 노드 197m)는 잘못 찍힌 노드다. 2026-11-28 에
//     같은 이름 노드가 200m 안인 승강장 556/762, 그중 이 조건으로 쓰는 승강장 188.
//   - PlatformHalfM 120m: 1~4호선 10량 승강장(약 200m)의 반에 끝 계단·통로 여유 20m. 그 안의 출구는 승강장 위 위치로
//     구분하지 않는다.
//   - PlatformAlongM 81m: 운영 GTFS 의 출입구↔승강장 쌍 3,480개 평균 통로 거리가 직선 모델(106m)과 같아지는
//     값(2026-11-28). 출구 사이 쏠림만 바꾸고 평균 진입·이탈 시간은 그대로 둔다. 궤적이 모이면 재보정한다.
const (
	PlatformCenterMatchM = 200.0
	PlatformHalfM        = 120.0
	PlatformAlongM       = 81.0
)

var stationNameNoise = regexp.MustCompile(`\(.*?\)|\s`)

// stationKey 는 역 이름 비교 키. 괄호 안·공백을 지우고 끝의 "역"을 뗀다.
func stationKey(name string) string {
	return strings.TrimSuffix(stationNameNoise.ReplaceAllString(name, ""), "역")
}

// platformCenters 는 승강장 stop 마다 출입구 통로 거리를 잴 중심 좌표와, 그중 OSM 역 노드를 쓴 승강장 수를 돌려준다.
// baseOf 는 부모역 id → 역 기준명, matched 는 부모역 id → 붙은 OSM 출입구. 부모역이 없는 stop 은 넣지 않는다.
func platformCenters(stops []ktdb.Row, parentOf, baseOf map[string]string, stations []osm.Station,
	matched map[string][]osm.Entrance) (map[string][2]float64, int) {
	byKey := map[string][]osm.Station{}
	for _, s := range stations {
		if k := stationKey(s.Name); k != "" {
			byKey[k] = append(byKey[k], s)
		}
	}
	platforms := map[string]int{}
	for _, s := range stops {
		if p := parentOf[s["stop_id"]]; p != "" {
			platforms[p]++
		}
	}
	out := map[string][2]float64{}
	fromStation := 0
	for _, s := range stops {
		p := parentOf[s["stop_id"]]
		if p == "" {
			continue
		}
		lat, lon := parseF(s["stop_lat"]), parseF(s["stop_lon"])
		stop := [2]float64{lat, lon}
		out[s["stop_id"]] = stop
		if platforms[p] != 1 || len(matched[p]) == 0 {
			continue
		}
		node, bestD, found := stop, PlatformCenterMatchM, false
		for _, st := range byKey[stationKey(baseOf[p])] {
			if d := haversineM(lat, lon, st.Lat, st.Lon); d <= bestD {
				node, bestD, found = [2]float64{st.Lat, st.Lon}, d, true
			}
		}
		if found && meanDistM(matched[p], node) < meanDistM(matched[p], stop) {
			out[s["stop_id"]] = node
			fromStation++
		}
	}
	return out, fromStation
}

// meanDistM 은 출입구들에서 c 까지 평균 직선거리(m).
func meanDistM(ents []osm.Entrance, c [2]float64) float64 {
	sum := 0.0
	for _, e := range ents {
		sum += haversineM(e.Lat, e.Lon, c[0], c[1])
	}
	return sum / float64(len(ents))
}

// entranceWalkM 은 출입구(lat, lon)에서 중심이 center 인 승강장까지의 통로 거리(m).
func entranceWalkM(lat, lon float64, center [2]float64) float64 {
	return math.Max(0, haversineM(lat, lon, center[0], center[1])-PlatformHalfM) + PlatformAlongM
}
