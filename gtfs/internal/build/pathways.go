package build

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

// 역 구내 통로(pathways.txt)의 시간과 거리. 1.0m/s·60초는 계단·개찰을 포함한 역 구내 보행 초기값이라 환승 소요 자료로
// 재보정한다. entrySeconds·exitSeconds 는 승강장 좌표 출입구의 진입·이탈 시간이고,
// backend/internal/route/station_slack.go 의 stationEntrySeconds·stationExitSeconds 와 같은 값이다.
const (
	// 아래 둘은 backend/internal/route/in_station_transfer.go 의 passageMetersPerSecond, passageStairSeconds 와 같은 값이다.
	pathwayWalkMetersPerSecond = 1.0
	pathwayStairSeconds        = 60
	// transfers 값이 없는 승강장 쌍과 출입구↔승강장 쌍을 잇는 최대 거리. 실제로 이어진 환승역의 승강장 거리보다 크고,
	// 이름만 같고 이어지지 않은 신촌 2호선↔경의중앙선 거리보다 작다(실측). 역 좌표 출처가 바뀌면 다시 잰다.
	pathwayFallbackMaxMeters = 500.0
	entrySeconds             = 120
	exitSeconds              = 60
	// 출구가 승강장 좌표에서 멀리 떨어진 역(청담·동작)을 담는 값이다(실측).
	// 역 좌표 출처나 OSM 추출본이 바뀌면 다시 잰다.
	entranceMatchMeters  = 350.0
	entranceEntrySeconds = 60 // OSM 출입구→승강장 계단·개찰(초기값, 궤적으로 재보정). 통로 거리÷pathwayWalkMetersPerSecond 를 더한다
	entranceExitSeconds  = 30 // 승강장→OSM 출입구. 더하는 값은 같다
)

var exitReferencePattern = regexp.MustCompile(`^[0-9]+(-[0-9]+)?$`)

// pathwayStatistics 는 stationPathways 가 보고서용으로 센 수. 항목의 뜻은 Report 에 있다.
type pathwayStatistics struct {
	FarPairs             int
	RealEntranceStations int
	FallbackStations     int
	NoEntrancePlatforms  int
	StationCenters       int
	// 출입구↔승강장 쌍마다 승강장 좌표까지 직선거리와 통로 거리(entranceWalkMeters)의 합·쌍 수.
	StraightSumMeters, WalkSumMeters float64
	EntrancePairs                    int
}

// stationPathways 는 부모역마다 출입구 stop 행(stop_id, stop_name, lat, lon, location_type 2, parent_station)과
// 통로 행(pathway_id, from_stop_id, to_stop_id, pathway_mode 1, is_bidirectional, traversal_time 초)을 만든다.
// parents 는 stationGroups 의 부모 행, stations 는 승강장 중심을 고를 OSM 역 노드(없으면 nil), lightStops 는 경전철 승강장이다.
func stationPathways(stops []ktdb.Row, parents [][]string, parentOf map[string]string, transfers []ktdb.Row,
	osmEntrances []osm.Entrance, stations []osm.Station,
	lightStops map[string]bool) (entrances, pathways [][]string, statistics pathwayStatistics) {
	builder := pathwayBuilder{transferSeconds: map[[2]string]int{}, baseOf: map[string]string{}, lightStops: lightStops}
	for _, transfer := range transfers {
		if seconds, err := strconv.Atoi(transfer["min_transfer_time"]); err == nil && seconds > 0 {
			builder.transferSeconds[[2]string{transfer["from_stop_id"], transfer["to_stop_id"]}] =
				seconds + ktdb.TransferSlackSeconds
		}
	}
	byParent := map[string][]ktdb.Row{}
	for _, stop := range stops {
		if parent := parentOf[stop["stop_id"]]; parent != "" {
			byParent[parent] = append(byParent[parent], stop)
		}
	}
	for _, parent := range parents {
		builder.baseOf[parent[0]] = parent[1]
	}
	matched := matchEntrances(stops, parentOf, osmEntrances)
	builder.centers, builder.statistics.StationCenters =
		platformCenters(stops, parentOf, builder.baseOf, stations, matched)
	ids := make([]string, 0, len(byParent))
	for parent := range byParent {
		ids = append(ids, parent)
	}
	sort.Strings(ids)
	for _, parent := range ids {
		children := byParent[parent]
		sort.Slice(children, func(i, j int) bool { return children[i]["stop_id"] < children[j]["stop_id"] })
		// 통로가 있는 역의 승강장은 OTP 가 도로에 직접 잇지 않고 출입구(location_type 2)로만 잇는다. GTFS 검증기도 같은
		// 규칙이다(pathway_unreachable_location). 그래서 승강장 사이 통로가 생기는 역에는 출입구를 꼭 둔다.
		switch {
		case len(matched[parent]) > 0:
			builder.addOSMEntrances(parent, children, matched[parent])
		case len(children) >= 2:
			builder.addPlatformEntrances(parent, children)
		}
		builder.addTransfers(children)
	}
	return builder.entrances, builder.pathways, builder.statistics
}

// pathwayBuilder 는 stationPathways 가 부모역을 돌며 모으는 행과 같이 쓰는 조회표.
type pathwayBuilder struct {
	transferSeconds map[[2]string]int     // (from_stop_id, to_stop_id) → transfers 가 있는 짝을 갈아타는 데 걸리는 시간
	baseOf          map[string]string     // 부모역 stop_id → 역명
	centers         map[string][2]float64 // 승강장 stop_id → 출입구 통로 거리를 잴 중심(platformCenters)
	lightStops      map[string]bool

	entrances, pathways [][]string
	statistics          pathwayStatistics
}

// addOSMEntrances 는 부모역 parent 의 OSM 출입구마다 출입구 행과,
// pathwayFallbackMaxMeters 안 승강장으로 가는 진입·이탈 통로를 넣는다.
func (b *pathwayBuilder) addOSMEntrances(parent string, children []ktdb.Row, matched []osm.Entrance) {
	b.statistics.RealEntranceStations++
	linked := map[string]bool{}
	for k, entrance := range matched {
		entranceID := fmt.Sprintf("EN_%s_%d", parent, k+1)
		name := entranceName(b.baseOf[parent], entrance)
		b.entrances = append(b.entrances,
			[]string{entranceID, name, formatCoordinate(entrance.Latitude), formatCoordinate(entrance.Longitude), "2", parent})
		for _, child := range children {
			id := child["stop_id"]
			meters := haversineMeters(entrance.Latitude, entrance.Longitude, parseFloat(child["stop_lat"]),
				parseFloat(child["stop_lon"]))
			if meters > pathwayFallbackMaxMeters {
				continue
			}
			linked[id] = true
			walkMeters := entranceWalkMeters(entrance.Latitude, entrance.Longitude, b.centers[id], b.lightStops[id])
			b.statistics.StraightSumMeters += meters
			b.statistics.WalkSumMeters += walkMeters
			b.statistics.EntrancePairs++
			walk := int(walkMeters / pathwayWalkMetersPerSecond)
			b.pathways = append(b.pathways,
				[]string{"PWI_" + entranceID + "_" + id, entranceID, id, "1", "0", strconv.Itoa(entranceEntrySeconds + walk)},
				[]string{"PWO_" + entranceID + "_" + id, id, entranceID, "1", "0", strconv.Itoa(entranceExitSeconds + walk)})
		}
	}
	for _, child := range children {
		if !linked[child["stop_id"]] {
			b.statistics.NoEntrancePlatforms++
		}
	}
}

// addPlatformEntrances 는 OSM 출입구가 없는 부모역 parent 의 승강장마다 승강장 좌표 출입구와 진입·이탈 통로를 넣는다.
func (b *pathwayBuilder) addPlatformEntrances(parent string, children []ktdb.Row) {
	b.statistics.FallbackStations++
	for _, row := range children {
		id, entranceID := row["stop_id"], "EN_"+row["stop_id"]
		b.entrances = append(b.entrances,
			[]string{entranceID, row["stop_name"], row["stop_lat"], row["stop_lon"], "2", parent})
		b.pathways = append(b.pathways,
			[]string{"PWI_" + id, entranceID, id, "1", "0", strconv.Itoa(entrySeconds)},
			[]string{"PWO_" + id, id, entranceID, "1", "0", strconv.Itoa(exitSeconds)})
	}
}

// addTransfers 는 같은 부모역 승강장 쌍마다 양방향 통로를 넣는다. 시간은 transferSeconds, 없으면 직선거리로 잰다. 다른 노선
// 승강장을 지나 출입구로 드나드는 길에도 쓰이고 거기에는 OTP 여유가 붙지 않으므로, 여유를 빼지 않은 시간을 넣는다.
func (b *pathwayBuilder) addTransfers(children []ktdb.Row) {
	for i := 0; i < len(children); i++ {
		for j := i + 1; j < len(children); j++ {
			from, to := children[i], children[j]
			seconds, ok := b.transferSeconds[[2]string{from["stop_id"], to["stop_id"]}]
			if !ok {
				seconds, ok = b.transferSeconds[[2]string{to["stop_id"], from["stop_id"]}]
			}
			if !ok {
				meters := haversineMeters(parseFloat(from["stop_lat"]), parseFloat(from["stop_lon"]),
					parseFloat(to["stop_lat"]), parseFloat(to["stop_lon"]))
				// 이름과 stationRadiusMeters 로 묶은 부모역이라 실제 환승역이라는 보장이 없다. 먼 쌍은 세기만 한다.
				if meters > pathwayFallbackMaxMeters {
					b.statistics.FarPairs++
					continue
				}
				seconds = int(meters/pathwayWalkMetersPerSecond) + pathwayStairSeconds
			}
			b.pathways = append(b.pathways, []string{"PW_" + from["stop_id"] + "_" + to["stop_id"], from["stop_id"],
				to["stop_id"], "1", "1", strconv.Itoa(seconds)})
		}
	}
}

// entranceName: 출구 번호 형식("3", "5-1")이면 "<역명> N번 출구". 그 밖의 ref("엘리베이터", "한강진역 2번출구")는
// OSM name 이 있으면 그대로, 없으면 "<역명> 출입구". ref 가 비면 name 을 보지 않고 "<역명> 출입구"(name 이 "3" 뿐인 노드 실재).
func entranceName(base string, entrance osm.Entrance) string {
	switch {
	case exitReferencePattern.MatchString(entrance.Reference):
		return base + " " + entrance.Reference + "번 출구"
	case entrance.Reference != "" && entrance.Name != "":
		return entrance.Name
	default:
		return base + " 출입구"
	}
}

// matchEntrances 는 OSM 출입구를 entranceMatchMeters 안에서 가장 가까운 승강장의 부모역에 붙인다. 승강장은 stop_id 순으로
// 보아 동률에서도 결정적이다. 역마다 출구 번호(숫자 우선)·좌표순.
func matchEntrances(stops []ktdb.Row, parentOf map[string]string, entrances []osm.Entrance) map[string][]osm.Entrance {
	sorted := append([]ktdb.Row(nil), stops...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i]["stop_id"] < sorted[j]["stop_id"] })
	out := map[string][]osm.Entrance{}
	for _, entrance := range entrances {
		best, bestMeters := "", entranceMatchMeters
		for _, stop := range sorted {
			parent := parentOf[stop["stop_id"]]
			if parent == "" {
				continue
			}
			if meters := haversineMeters(entrance.Latitude, entrance.Longitude,
				parseFloat(stop["stop_lat"]), parseFloat(stop["stop_lon"])); meters < bestMeters {
				best, bestMeters = parent, meters
			}
		}
		if best != "" {
			out[best] = append(out[best], entrance)
		}
	}
	for parent := range out {
		entrances := out[parent]
		sort.Slice(entrances, func(i, j int) bool {
			numberI, errI := strconv.Atoi(entrances[i].Reference)
			numberJ, errJ := strconv.Atoi(entrances[j].Reference)
			switch {
			case errI == nil && errJ == nil && numberI != numberJ:
				return numberI < numberJ
			case (errI == nil) != (errJ == nil):
				return errI == nil
			case entrances[i].Reference != entrances[j].Reference:
				return entrances[i].Reference < entrances[j].Reference
			case entrances[i].Latitude != entrances[j].Latitude:
				return entrances[i].Latitude < entrances[j].Latitude
			default:
				return entrances[i].Longitude < entrances[j].Longitude
			}
		})
	}
	return out
}

// unpairedTransfers 는 transfers.txt 행 중 두 stop 의 부모역이 달라 통로가 생기지 않는 행의 수.
func unpairedTransfers(transfers []ktdb.Row, parentOf map[string]string) int {
	count := 0
	for _, transfer := range transfers {
		if parentOf[transfer["from_stop_id"]] != parentOf[transfer["to_stop_id"]] {
			count++
		}
	}
	return count
}
