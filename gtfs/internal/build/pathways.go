package build

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

// 역 구내 통로(pathways.txt) 상수. 수치 근거는 docs/gtfs-generator.md.
//   - 부모역 안 자식 stop(노선별 승강장) 사이에 walkway pathway 를 둔다.
//   - 환승 통과시간은 transfers.txt 값이 있으면 그 값, 없으면 직선거리÷PathwayWalkMPS + PathwayStairSeconds.
//     1.0 m/s·60초는 계단·개찰 포함 역 구내 보행 placeholder(2026-09-13). 서울교통공사 환승 소요 자료로 재보정한다.
//     거리 폴백은 PathwayFallbackMaxMeters 까지만 — 기준명+800m 로 묶인 부모역이 실제 환승역이라는 보장이 없다.
//     상한에 걸린 쌍 수는 보고서에 남긴다.
//   - 통로가 있는 역의 승강장은 OTP 가 도로에 직접 잇지 않고 출입구(location_type 2)만 잇는다. GTFS 검증기도 같은
//     규칙이다(pathway_unreachable_location).
//   - 출입구는 OSM railway=subway_entrance(otp/data/subway-entrances.csv)를 가장 가까운 승강장이
//     EntranceMatchMeters 안에 있는 역에 붙인다. 출입구↔승강장 통로는 EntranceEntrySeconds/EntranceExitSeconds +
//     통로 거리(platform_center.go 의 entranceWalkMeters)÷PathwayWalkMPS 이고, 승강장 좌표가 출입구에서
//     PathwayFallbackMaxMeters 안일 때만 만든다. OSM 출입구가 없는 역(bbox 밖 등)은 자식 2개 이상일
//     때만 승강장 좌표에 출입구를 두고 진입 EntrySeconds·이탈 ExitSeconds 통로로 잇는다. 통로가 있는 역에서 출입구
//     통로를 하나도 못 받은 승강장은 도로에 닿지 않으므로 그 수를 보고한다(NoEntrancePlatforms).
//     EntrySeconds/ExitSeconds 는 backend/internal/route/station_slack.go 의
//     StationEntrySeconds/StationExitSeconds 와 같은 값이다.
//   - transfers.txt 쌍인데 부모역이 갈린 경우는 통로를 만들지 않고 개수만 보고한다(unpairedTransfers).
const (
	PathwayWalkMPS           = 1.0
	PathwayStairSeconds      = 60
	PathwayFallbackMaxMeters = 500.0
	EntrySeconds             = 120
	ExitSeconds              = 60
	// 350m: 청담역 출구 8개가 KTDB 승강장 좌표에서 264~343m(OSM stop_area 관계로 청담역 출구 확인), 동작 9번 255m.
	// 250m 면 250~350m 대 16개(청담 8·잠실 2·마곡 2·예술회관 1·동작 1·왕십리 1·의정부 1)가 탈락한다(2026-09-13 실측).
	// 350m 에서 오부착 1건(상왕십리 4번 출구가 상왕십리 승강장 862m·왕십리 326m 라 왕십리에 붙음)은 감수.
	EntranceMatchMeters  = 350.0
	EntranceEntrySeconds = 60 // 실제 출입구→승강장: 계단·개찰 상수 + 통로 거리÷PathwayWalkMPS. placeholder(2026-09-13), Phase 3 궤적으로 재보정
	EntranceExitSeconds  = 30 // 승강장→실제 출입구
)

// pathwayStats 는 stationPathways 가 보고서용으로 센 수.
type pathwayStats struct {
	FarPairs         int // transfers 값 없이 PathwayFallbackMaxMeters 를 넘어 통로를 안 만든 승강장 쌍
	RealEntranceStns int // OSM 출입구가 붙은 부모역
	FallbackStns     int // OSM 출입구가 없어 승강장 좌표 출입구로 대신한 부모역(자식 2개 이상)
	// OSM 출입구가 붙은 역인데 PathwayFallbackMaxMeters 안에 출입구가 없어 통로를 못 받은 승강장. 0 이 아니면 그 승강장은
	// 고립된다
	NoEntrancePlatforms int
	StationCenters      int // 통로 거리를 OSM 역 노드 중심으로 잰 승강장(나머지는 승강장 좌표)
	// 출입구↔승강장 쌍마다 승강장 좌표까지 직선거리와 통로 거리(entranceWalkMeters)의 합·쌍 수. 평균이 어긋나면 평균 걷기
	// 상수를 다시 맞춘다(platform_center.go)
	StraightSumMeters, WalkSumMeters float64
	EntrancePairs                    int
}

// stationPathways 는 부모역마다 출입구 stop 행(stop_id, stop_name, lat, lon, location_type 2, parent_station)과
// 통로 행(pathway_id, from_stop_id, to_stop_id, pathway_mode 1, is_bidirectional, traversal_time 초)을 만든다.
// OSM 출입구가 붙은 역은 출입구마다 PathwayFallbackMaxMeters 안 승강장과 진입·이탈 단방향 통로, 없으면 자식 2개 이상일
// 때 승강장 좌표 출입구.
// 자식 2개 이상이면 승강장 쌍마다 양방향 walkway. parents 는 stationGroups 의 부모 행. stations 는 승강장 중심을 고를
// OSM 역 노드(없으면 nil → 승강장 좌표), lightStops 는 경전철 승강장 stop_id. stop_id·출구 번호 정렬로 출력이 결정적이다.
func stationPathways(stops []ktdb.Row, parents [][]string, parentOf map[string]string, transfers []ktdb.Row,
	osmEntrances []osm.Entrance, stations []osm.Station,
	lightStops map[string]bool) (entrances, pathways [][]string, st pathwayStats) {
	b := pathwayBuilder{minTime: map[[2]string]int{}, baseOf: map[string]string{}, lightStops: lightStops}
	for _, t := range transfers {
		if n, err := strconv.Atoi(t["min_transfer_time"]); err == nil && n > 0 {
			b.minTime[[2]string{t["from_stop_id"], t["to_stop_id"]}] = n
		}
	}
	byParent := map[string][]ktdb.Row{}
	for _, s := range stops {
		if p := parentOf[s["stop_id"]]; p != "" {
			byParent[p] = append(byParent[p], s)
		}
	}
	for _, p := range parents {
		b.baseOf[p[0]] = p[1]
	}
	matched := matchEntrances(stops, parentOf, osmEntrances)
	b.centers, b.st.StationCenters = platformCenters(stops, parentOf, b.baseOf, stations, matched)
	ids := make([]string, 0, len(byParent))
	for p := range byParent {
		ids = append(ids, p)
	}
	sort.Strings(ids)
	for _, p := range ids {
		kids := byParent[p]
		sort.Slice(kids, func(i, j int) bool { return kids[i]["stop_id"] < kids[j]["stop_id"] })
		switch {
		case len(matched[p]) > 0:
			b.addOSMEntrances(p, kids, matched[p])
		case len(kids) >= 2:
			b.addPlatformEntrances(p, kids)
		}
		b.addTransfers(kids)
	}
	return b.entrances, b.pathways, b.st
}

// pathwayBuilder 는 stationPathways 가 부모역을 돌며 모으는 행과 같이 쓰는 조회표.
type pathwayBuilder struct {
	minTime    map[[2]string]int     // (from_stop_id, to_stop_id) → transfers 의 min_transfer_time(초)
	baseOf     map[string]string     // 부모역 stop_id → 역명
	centers    map[string][2]float64 // 승강장 stop_id → 출입구 통로 거리를 잴 중심(platformCenters)
	lightStops map[string]bool

	entrances, pathways [][]string
	st                  pathwayStats
}

// addOSMEntrances 는 부모역 p 의 OSM 출입구마다 출입구 행과, PathwayFallbackMaxMeters 안 승강장으로 가는 진입·이탈 통로를 넣는다.
func (b *pathwayBuilder) addOSMEntrances(p string, kids []ktdb.Row, matched []osm.Entrance) {
	b.st.RealEntranceStns++
	linked := map[string]bool{}
	for k, e := range matched {
		en := fmt.Sprintf("EN_%s_%d", p, k+1)
		name := entranceName(b.baseOf[p], e)
		b.entrances = append(b.entrances, []string{en, name, fmtCoord(e.Lat), fmtCoord(e.Lon), "2", p})
		for _, kid := range kids {
			id := kid["stop_id"]
			d := haversineMeters(e.Lat, e.Lon, parseF(kid["stop_lat"]), parseF(kid["stop_lon"]))
			if d > PathwayFallbackMaxMeters {
				continue
			}
			linked[id] = true
			walkMeters := entranceWalkMeters(e.Lat, e.Lon, b.centers[id], b.lightStops[id])
			b.st.StraightSumMeters += d
			b.st.WalkSumMeters += walkMeters
			b.st.EntrancePairs++
			walk := int(walkMeters / PathwayWalkMPS)
			b.pathways = append(b.pathways,
				[]string{"PWI_" + en + "_" + id, en, id, "1", "0", strconv.Itoa(EntranceEntrySeconds + walk)},
				[]string{"PWO_" + en + "_" + id, id, en, "1", "0", strconv.Itoa(EntranceExitSeconds + walk)})
		}
	}
	for _, kid := range kids {
		if !linked[kid["stop_id"]] {
			b.st.NoEntrancePlatforms++
		}
	}
}

// addPlatformEntrances 는 OSM 출입구가 없는 부모역 p 의 승강장마다 승강장 좌표 출입구와 진입·이탈 통로를 넣는다.
func (b *pathwayBuilder) addPlatformEntrances(p string, kids []ktdb.Row) {
	b.st.FallbackStns++
	for _, k := range kids {
		id, en := k["stop_id"], "EN_"+k["stop_id"]
		b.entrances = append(b.entrances, []string{en, k["stop_name"], k["stop_lat"], k["stop_lon"], "2", p})
		b.pathways = append(b.pathways,
			[]string{"PWI_" + id, en, id, "1", "0", strconv.Itoa(EntrySeconds)},
			[]string{"PWO_" + id, id, en, "1", "0", strconv.Itoa(ExitSeconds)})
	}
}

// addTransfers 는 같은 부모역 승강장 쌍마다 양방향 통로를 넣는다. 시간은 transfers 값, 없으면 직선거리로 잰다.
func (b *pathwayBuilder) addTransfers(kids []ktdb.Row) {
	for i := 0; i < len(kids); i++ {
		for j := i + 1; j < len(kids); j++ {
			from, to := kids[i], kids[j]
			seconds, ok := b.minTime[[2]string{from["stop_id"], to["stop_id"]}]
			if !ok {
				seconds, ok = b.minTime[[2]string{to["stop_id"], from["stop_id"]}]
			}
			if !ok {
				d := haversineMeters(parseF(from["stop_lat"]), parseF(from["stop_lon"]),
					parseF(to["stop_lat"]), parseF(to["stop_lon"]))
				if d > PathwayFallbackMaxMeters {
					b.st.FarPairs++
					continue
				}
				seconds = int(d/PathwayWalkMPS) + PathwayStairSeconds
			}
			b.pathways = append(b.pathways, []string{"PW_" + from["stop_id"] + "_" + to["stop_id"], from["stop_id"],
				to["stop_id"], "1", "1", strconv.Itoa(seconds)})
		}
	}
}

var exitRefRe = regexp.MustCompile(`^[0-9]+(-[0-9]+)?$`)

// entranceName: 출구 번호 형식("3", "5-1")이면 "<역명> N번 출구". 그 밖의 ref("엘리베이터", "한강진역 2번출구")는
// OSM name 이 있으면 그대로, 없으면 "<역명> 출입구". ref 가 비면 name 을 보지 않고 "<역명> 출입구"(name 이 "3" 뿐인 노드 실재).
func entranceName(base string, e osm.Entrance) string {
	switch {
	case exitRefRe.MatchString(e.Ref):
		return base + " " + e.Ref + "번 출구"
	case e.Ref != "" && e.Name != "":
		return e.Name
	default:
		return base + " 출입구"
	}
}

// matchEntrances 는 OSM 출입구를 EntranceMatchMeters 안에서 가장 가까운 승강장의 부모역에 붙인다. 승강장은 stop_id 순으로
// 보아 동률에서도 결정적이다. 역마다 출구 번호(숫자 우선)·좌표순.
func matchEntrances(stops []ktdb.Row, parentOf map[string]string, ents []osm.Entrance) map[string][]osm.Entrance {
	sorted := append([]ktdb.Row(nil), stops...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i]["stop_id"] < sorted[j]["stop_id"] })
	out := map[string][]osm.Entrance{}
	for _, e := range ents {
		best, bestD := "", EntranceMatchMeters
		for _, s := range sorted {
			p := parentOf[s["stop_id"]]
			if p == "" {
				continue
			}
			if d := haversineMeters(e.Lat, e.Lon, parseF(s["stop_lat"]), parseF(s["stop_lon"])); d < bestD {
				best, bestD = p, d
			}
		}
		if best != "" {
			out[best] = append(out[best], e)
		}
	}
	for p := range out {
		es := out[p]
		sort.Slice(es, func(i, j int) bool {
			ni, ei := strconv.Atoi(es[i].Ref)
			nj, ej := strconv.Atoi(es[j].Ref)
			switch {
			case ei == nil && ej == nil && ni != nj:
				return ni < nj
			case (ei == nil) != (ej == nil):
				return ei == nil
			case es[i].Ref != es[j].Ref:
				return es[i].Ref < es[j].Ref
			case es[i].Lat != es[j].Lat:
				return es[i].Lat < es[j].Lat
			default:
				return es[i].Lon < es[j].Lon
			}
		})
	}
	return out
}

// unpairedTransfers 는 transfers.txt 행 중 두 stop 의 부모역이 달라 통로가 생기지 않는 행의 수.
func unpairedTransfers(transfers []ktdb.Row, parentOf map[string]string) int {
	n := 0
	for _, t := range transfers {
		if parentOf[t["from_stop_id"]] != parentOf[t["to_stop_id"]] {
			n++
		}
	}
	return n
}
