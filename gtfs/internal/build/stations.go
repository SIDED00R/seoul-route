package build

import (
	"math"
	"sort"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
)

// stationRadiusMeters: 같은 기준명 stop 을 한 역으로 묶는 반경. 한 역 승강장 사이 최대 거리(신촌 2호선↔경의중앙선)보다 크고,
// 이 반경을 넘는 같은 기준명은 동명이역(양평)뿐이다(ktdb 가 좌표를 고친 뒤 실측).
const stationRadiusMeters = 800

// addStations 는 승강장·부모역·출입구 행을 넣고 transfers.txt 와 pathways.txt 를 쓴다.
func addStations(writer *writer, feed *feed, sources sources, report *Report) {
	subway := sources.subway
	parents, parentOf := stationGroups(subway.Stops)
	for _, stop := range subway.Stops {
		feed.stopRows = append(feed.stopRows,
			[]string{stop["stop_id"], stop["stop_name"], stop["stop_lat"], stop["stop_lon"], "", parentOf[stop["stop_id"]]})
	}
	for _, parent := range parents {
		feed.stopRows = append(feed.stopRows, append(parent, "1", ""))
	}
	transferRows := [][]string{}
	for _, transfer := range subway.Transfers {
		transferRows = append(transferRows, []string{transfer["from_stop_id"], transfer["to_stop_id"],
			transfer["transfer_type"], transfer["min_transfer_time"]})
	}
	transferHeader := []string{"from_stop_id", "to_stop_id", "transfer_type", "min_transfer_time"}
	writer.writeTable("transfers.txt", transferHeader, transferRows)
	entranceRows, pathwayRows, statistics := stationPathways(subway.Stops, parents, parentOf, subway.Transfers,
		sources.entrances, sources.stations, lightRailStops(subway))
	feed.stopRows = append(feed.stopRows, entranceRows...)
	writer.writeTable("pathways.txt", []string{"pathway_id", "from_stop_id", "to_stop_id", "pathway_mode",
		"is_bidirectional", "traversal_time"}, pathwayRows)
	report.EntranceCount = len(entranceRows)
	report.PathwayCount = len(pathwayRows)
	report.UnpairedTransferCount = unpairedTransfers(subway.Transfers, parentOf)
	report.FarPairCount = statistics.FarPairs
	report.RealEntranceStationCount = statistics.RealEntranceStations
	report.FallbackEntranceStationCount = statistics.FallbackStations
	report.NoEntrancePlatformCount = statistics.NoEntrancePlatforms
	report.StationCenterCount = statistics.StationCenters
	if statistics.EntrancePairs > 0 {
		report.EntranceStraightMeanMeters = statistics.StraightSumMeters / float64(statistics.EntrancePairs)
		report.EntranceWalkMeanMeters = statistics.WalkSumMeters / float64(statistics.EntrancePairs)
	}
}

// stationGroups 는 지하철 stop 을 부모역(location_type=1)으로 묶는다. 규칙: 괄호 앞 기준명이 같고 서로
// stationRadiusMeters 이내. 부모 좌표는 자식 평균. 반환: 부모 행(stop_id, stop_name, lat, lon), stop_id → 부모 id.
// 역 단위로 묶어 두면 OTP 가 stopLocation 요청에서 여정에 맞는 stop 을 고른다.
func stationGroups(stops []ktdb.Row) (parents [][]string, parentOf map[string]string) {
	byBase, order := clusterStations(stops)
	parentOf = map[string]string{}
	sort.Strings(order)
	for _, base := range order {
		for i, cluster := range byBase[base] {
			id := "ST_" + base
			if i > 0 {
				id += "_" + strings.Repeat("2", i) // 동명이역: 두 번째 그룹부터 접미사
			}
			count := float64(len(cluster.ids))
			parents = append(parents,
				[]string{id, base, formatCoordinate(cluster.latitude / count), formatCoordinate(cluster.longitude / count)})
			for _, stopID := range cluster.ids {
				parentOf[stopID] = id
			}
		}
	}
	return parents, parentOf
}

// stationCluster 는 한 부모역으로 묶인 stop 들이다.
type stationCluster struct {
	ids                 []string
	latitude, longitude float64 // 누적 합
}

// clusterStations 는 stop 을 기준명별 묶음으로 나눈다. order 는 기준명이 처음 나온 순서다.
func clusterStations(stops []ktdb.Row) (byBase map[string][]*stationCluster, order []string) {
	// stop_id 로 정렬해 동명이역(양평)의 부모 ID 접미사와 부모 좌표가 입력 순서와 상관없이 같게 한다.
	sorted := append([]ktdb.Row(nil), stops...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i]["stop_id"] < sorted[j]["stop_id"] })
	byBase = map[string][]*stationCluster{}
	for _, stop := range sorted {
		base := baseName(stop["stop_name"])
		latitude, longitude := parseFloat(stop["stop_lat"]), parseFloat(stop["stop_lon"])
		var joined *stationCluster
		for _, cluster := range byBase[base] {
			count := float64(len(cluster.ids))
			if haversineMeters(latitude, longitude, cluster.latitude/count, cluster.longitude/count) <= stationRadiusMeters {
				joined = cluster
				break
			}
		}
		if joined == nil {
			if _, ok := byBase[base]; !ok {
				order = append(order, base)
			}
			joined = &stationCluster{}
			byBase[base] = append(byBase[base], joined)
		}
		joined.ids = append(joined.ids, stop["stop_id"])
		joined.latitude += latitude
		joined.longitude += longitude
	}
	return byBase, order
}

// baseName 은 "서울(4호선)" → "서울". 괄호가 없으면 그대로.
func baseName(name string) string {
	if i := strings.Index(name, "("); i >= 0 {
		name = name[:i]
	}
	return strings.TrimSpace(name)
}

func haversineMeters(latitude1, longitude1, latitude2, longitude2 float64) float64 {
	const earthRadiusMeters = 6371000.0
	toRadians := func(degrees float64) float64 { return degrees * math.Pi / 180 }
	deltaLatitudeRadians := toRadians(latitude2 - latitude1)
	deltaLongitudeRadians := toRadians(longitude2 - longitude1)
	haversine := math.Sin(deltaLatitudeRadians/2)*math.Sin(deltaLatitudeRadians/2) +
		math.Cos(toRadians(latitude1))*math.Cos(toRadians(latitude2))*
			math.Sin(deltaLongitudeRadians/2)*math.Sin(deltaLongitudeRadians/2)
	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(haversine))
}
