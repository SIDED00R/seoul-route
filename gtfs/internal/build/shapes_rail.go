package build

import (
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/geo"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/railpath"
)

// 도시철도 노선 → OSM 노선 관계의 ref(otp/extract_rail.py 가 뽑는 값, 2026-09-19 서울 추출본 기준). 선로를 같이 쓰는
// 관계가 여럿이면 다 적는다(공항철도 일반·직통). OSM 에서 ref 가 바뀌면 그 노선은 shape 없이 역 사이 직선으로 돌아간다 —
// 빌드 보고의 "선로를 못 찾은 역 간 구간" 수로 드러난다.
var railReferencesByRoute = map[string][]string{
	"K_AP": {"공항철도", "AREX"},
	"K_GC": {"경춘"},
	"K_I1": {"인천1"},
	"K_I2": {"I2"},
	"K_KJ": {"경의·중앙"},
	"K_KK": {"경강"},
	"K_KP": {"김포 골드라인"},
	"K_SB": {"신분당"},
	"K_SD": {"수인·분당", "경의·중앙"}, // 왕십리–청량리는 경의중앙선 선로를 같이 쓴다
	"K_SH": {"서해"},
	"K_SL": {"Silim"},
	"K_UI": {"U"},
	"K_WS": {"W"},
}

// 파일럿에 남는 노선은 route_short_name 으로 찾는다.
var railReferencesByName = map[string][]string{
	"서해선":   {"서해"},
	"GTX-A": {"GTX-A"},
}

// railStopSnapMeters: 선로에 붙은 자리가 역 좌표에서 이보다 멀면 shape 가 역 좌표를 거치게 한다. OTP 2.10 은
// shape_dist_traveled 자리가 역에서 150m 넘게 떨어진 trip 을 통째로 직선으로 되돌린다(실측).
// 역 좌표 출처나 OSM 추출본이 바뀌면 빌드 보고의 shape 경고 수로 다시 확인한다.
const railStopSnapMeters = 100.0

// railReferences 는 노선의 OSM ref 들. 모르는 노선이면 nil.
func railReferences(routeID, shortName string) []string {
	if rest, ok := strings.CutPrefix(routeID, "M_"); ok { // M_<호선>, 급행은 M_<호선>_X
		return []string{strings.TrimSuffix(rest, "_X")}
	}
	if references, ok := railReferencesByRoute[routeID]; ok {
		return references
	}
	return railReferencesByName[shortName]
}

type railShapeStatistics struct {
	Shapes       int // 만든 shape 수(노선·정차 순서가 같은 trip 은 하나를 같이 쓴다)
	StraightHops int // 선로를 못 찾아 직선으로 이은 역 간 구간(노선·역 쌍 단위)
	NoShapeTrips int // 어느 구간도 선로를 못 찾아 shape 없이 둔 trip
}

func addRailShapes(feed *feed, sources sources, report *Report) {
	routeNames := map[string]string{}
	for _, route := range feed.routes {
		routeNames[route[0]] = route[2]
	}
	stopAt := map[string]geo.Point{}
	for _, stop := range sources.subway.Stops {
		stopAt[stop["stop_id"]] = geo.Point{Latitude: parseFloat(stop["stop_lat"]), Longitude: parseFloat(stop["stop_lon"])}
	}
	railRows, statistics := railShapes(sources.rail, feed.trips, feed.stopTimes, routeNames, stopAt)
	feed.shapes = append(feed.shapes, railRows...)
	report.RailShapeCount, report.RailStraightHopCount = statistics.Shapes, statistics.StraightHops
	report.RailNoShapeTripCount = statistics.NoShapeTrips
}

// railShapes 는 도시철도 trip 의 shape 를 만들어 trips 의 shape_id 와 stop_times 의 shape_dist_traveled 를 채우고
// shapes.txt 행을 돌려준다. 역 사이는 그 노선의 OSM 선로를 따라 잇고, 선로를 못 찾은 구간은 역 좌표를 직선으로 잇는다.
// routeNames 는 route_id → route_short_name, stopAt 은 stop_id → 좌표. stop_times 는 trip 별로 이어져 있고 정차 순이다.
func railShapes(ways []osm.RailWay, trips, stopTimes [][]string, routeNames map[string]string,
	stopAt map[string]geo.Point) (shapes [][]string, statistics railShapeStatistics) {
	builder := railShapeBuilder{waysByReference: map[string][]osm.RailWay{}, graphs: map[string]*railpath.Graph{},
		hops: map[string]railHop{}, stopAt: stopAt, shapeOf: map[string]string{},
		distancesMetersByShape: map[string][]float64{}}
	for _, way := range ways {
		builder.waysByReference[way.Reference] = append(builder.waysByReference[way.Reference], way)
	}
	rowsOf := map[string][]int{} // trip_id → stop_times 행 번호
	for i, stopTime := range stopTimes {
		rowsOf[stopTime[stopTimeTripColumn]] = append(rowsOf[stopTime[stopTimeTripColumn]], i)
	}
	for _, trip := range trips {
		routeID := trip[tripRouteColumn]
		if strings.HasPrefix(routeID, "B_") {
			continue
		}
		rows := rowsOf[trip[tripIDColumn]]
		references := railReferences(routeID, routeNames[routeID])
		if references == nil || len(rows) < 2 {
			builder.statistics.NoShapeTrips++
			continue
		}
		ids := make([]string, len(rows))
		for position, i := range rows {
			ids[position] = stopTimes[i][stopTimeStopColumn]
		}
		shapeID := builder.shapeFor(routeID, references, ids)
		if shapeID == "" {
			builder.statistics.NoShapeTrips++
			continue
		}
		trip[tripShapeColumn] = shapeID
		for position, i := range rows {
			stopTimes[i][stopTimeDistanceColumn] = formatDistance(builder.distancesMetersByShape[shapeID][position])
		}
	}
	return builder.shapes, builder.statistics
}

// railHop 은 이웃한 두 역 사이의 경로선. ok 가 false 면 선로를 못 찾아 역 좌표를 직선으로 이은 것이다.
type railHop struct {
	points []geo.Point
	ok     bool
}

// railShapeBuilder 는 railShapes 가 trip 을 돌며 다시 쓰는 것: 노선별 선로 그래프, 역 사이 경로선, 이미 만든 shape.
type railShapeBuilder struct {
	waysByReference        map[string][]osm.RailWay
	graphs                 map[string]*railpath.Graph // 선로 ref 묶음 → 그래프
	hops                   map[string]railHop         // 선로 ref 묶음+역 쌍 → 경로선
	stopAt                 map[string]geo.Point
	shapeOf                map[string]string    // 노선+정차 순서 → shape_id("" 는 shape 없음)
	distancesMetersByShape map[string][]float64 // shape_id → 정차별 shape_dist_traveled
	shapes                 [][]string
	statistics             railShapeStatistics
}

func (b *railShapeBuilder) graphOf(references []string) *railpath.Graph {
	key := strings.Join(references, "|")
	if graph, ok := b.graphs[key]; ok {
		return graph
	}
	var all []osm.RailWay
	for _, reference := range references {
		all = append(all, b.waysByReference[reference]...)
	}
	b.graphs[key] = railpath.NewGraph(all)
	return b.graphs[key]
}

// hop 은 references 선로 위에서 fromID 역과 toID 역을 잇는 경로선이다.
func (b *railShapeBuilder) hop(references []string, fromID, toID string) railHop {
	key := strings.Join(references, "|") + "|" + fromID + ">" + toID
	if hop, ok := b.hops[key]; ok {
		return hop
	}
	var hop railHop
	from, to := b.stopAt[fromID], b.stopAt[toID]
	hop.points, hop.ok = b.graphOf(references).Path(from, to)
	if hop.ok { // 선로에 붙은 자리가 역 좌표에서 멀면 역 좌표를 거치게 한다
		if geo.DistanceMeters(from, hop.points[0]) > railStopSnapMeters {
			hop.points = append([]geo.Point{from}, hop.points...)
		}
		if geo.DistanceMeters(to, hop.points[len(hop.points)-1]) > railStopSnapMeters {
			hop.points = append(hop.points, to)
		}
	} else {
		hop.points = []geo.Point{from, to}
		b.statistics.StraightHops++
	}
	b.hops[key] = hop
	return hop
}

// shapeFor 는 노선 routeID 가 ids 순서로 정차하는 trip 의 shape_id 다. 처음 보는 순서면 shape 를 만들고, 선로를 한
// 구간도 못 찾으면 shape 없이 "" 이다.
func (b *railShapeBuilder) shapeFor(routeID string, references, ids []string) string {
	key := routeID + "|" + strings.Join(ids, ">")
	if shapeID, seen := b.shapeOf[key]; seen {
		return shapeID
	}
	var points []geo.Point
	distancesMeters := make([]float64, len(ids))
	found := false
	for position := 1; position < len(ids); position++ {
		hop := b.hop(references, ids[position-1], ids[position])
		found = found || hop.ok
		points = append(points, hop.points...) // 앞 구간 끝점과 같은 점은 shapeRows 가 한 번만 쓴다
		cumulativeMeters := geo.CumulativeMeters(points)
		distancesMeters[position] = cumulativeMeters[len(cumulativeMeters)-1]
	}
	shapeID := ""
	if found {
		b.statistics.Shapes++
		shapeID = "R_" + formatInt(b.statistics.Shapes)
		b.shapes = append(b.shapes, shapeRows(shapeID, points)...)
		b.distancesMetersByShape[shapeID] = distancesMeters
	}
	b.shapeOf[key] = shapeID
	return shapeID
}
