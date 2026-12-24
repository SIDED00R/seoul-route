// Package railpath 는 OSM 선로로 그래프를 만들어 두 역 사이를 선로를 따라 잇는다.
package railpath

import (
	"container/heap"
	"math"

	"github.com/SIDED00R/seoul-route/gtfs/internal/geo"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

// 역을 가까운 선로점에 붙이고, 직선거리 대비 지나치게 우회하는 경로는 버린다. 서울 도시철도의 역 간 구간으로 확인한
// 초기값이다(실측). OSM 추출본이나 역 좌표 출처가 바뀌면 빌드 보고서의 "선로를 못 찾은 역 간 구간" 수로 다시 본다.
const (
	stepMeters        = 40.0
	snapMeters        = 250.0
	snapPenalty       = 3.0
	detourFactor      = 2.5
	detourSlackMeters = 800.0
)

const cellDegrees = 0.003 // 격자 한 칸(위도 약 330m). snapMeters 보다 커서 이웃 9칸이면 후보를 다 본다

type edge struct {
	to     int
	meters float64
}

// Graph 는 한 노선(또는 선로를 같이 쓰는 노선 묶음)의 선로 그래프다. 방향은 가리지 않는다.
type Graph struct {
	points    []geo.Point
	adjacency [][]edge
	grid      map[[2]int][]int
}

// NewGraph 는 선로들을 stepMeters 간격으로 쪼개 그래프를 만든다. OSM 노드 ID 가 같으면 같은 정점이다.
func NewGraph(ways []osm.RailWay) *Graph {
	graph := &Graph{grid: map[[2]int][]int{}}
	byID := map[int64]int{}
	vertex := func(node osm.RailNode) int {
		if i, ok := byID[node.ID]; ok {
			return i
		}
		byID[node.ID] = graph.add(geo.Point{Latitude: node.Latitude, Longitude: node.Longitude})
		return byID[node.ID]
	}
	for _, way := range ways {
		for i := 1; i < len(way.Nodes); i++ {
			fromNode, toNode := way.Nodes[i-1], way.Nodes[i]
			previous := vertex(fromNode)
			last := vertex(toNode)
			first := geo.Point{Latitude: fromNode.Latitude, Longitude: fromNode.Longitude}
			second := geo.Point{Latitude: toNode.Latitude, Longitude: toNode.Longitude}
			count := int(math.Ceil(geo.DistanceMeters(first, second) / stepMeters))
			for k := 1; k < count; k++ {
				current := graph.add(geo.Lerp(first, second, float64(k)/float64(count)))
				graph.link(previous, current)
				previous = current
			}
			graph.link(previous, last)
		}
	}
	return graph
}

func (g *Graph) add(point geo.Point) int {
	g.points = append(g.points, point)
	g.adjacency = append(g.adjacency, nil)
	i := len(g.points) - 1
	cell := cellOf(point)
	g.grid[cell] = append(g.grid[cell], i)
	return i
}

func (g *Graph) link(first, second int) {
	if first == second {
		return
	}
	meters := geo.DistanceMeters(g.points[first], g.points[second])
	g.adjacency[first] = append(g.adjacency[first], edge{second, meters})
	g.adjacency[second] = append(g.adjacency[second], edge{first, meters})
}

func cellOf(point geo.Point) [2]int {
	return [2]int{int(math.Floor(point.Latitude / cellDegrees)), int(math.Floor(point.Longitude / cellDegrees))}
}

// near 는 point 에서 snapMeters 안에 있는 정점과 그 거리.
func (g *Graph) near(point geo.Point) map[int]float64 {
	out := map[int]float64{}
	cell := cellOf(point)
	for deltaY := -1; deltaY <= 1; deltaY++ {
		for deltaX := -1; deltaX <= 1; deltaX++ {
			for _, i := range g.grid[[2]int{cell[0] + deltaY, cell[1] + deltaX}] {
				if meters := geo.DistanceMeters(point, g.points[i]); meters <= snapMeters {
					out[i] = meters
				}
			}
		}
	}
	return out
}

// Path 는 first 에서 second 까지 선로를 따라가는 점들을 돌려준다. 양쪽 역 근처에 선로가 없거나, 이어지지 않거나, 우회 상한을
// 넘으면 false.
func (g *Graph) Path(first, second geo.Point) ([]geo.Point, bool) {
	sources, destination := g.near(first), g.near(second)
	if len(sources) == 0 || len(destination) == 0 {
		return nil, false
	}
	goal, from := g.shortest(sources, destination)
	if goal < 0 {
		return nil, false
	}
	var reversed []geo.Point
	for vertex := goal; vertex >= 0; vertex = from[vertex] {
		reversed = append(reversed, g.points[vertex])
	}
	path := make([]geo.Point, len(reversed))
	for i, point := range reversed {
		path[len(reversed)-1-i] = point
	}
	cumulativeMeters := geo.CumulativeMeters(path)
	if cumulativeMeters[len(cumulativeMeters)-1] > geo.DistanceMeters(first, second)*detourFactor+detourSlackMeters {
		return nil, false
	}
	return path, true
}

// shortest 는 sources 점들(점 번호 → 역까지 거리)에서 destinations 점들까지 비용이 가장 작은 도착 점 번호와
// 되짚을 앞 점 표를 돌려준다.
// 이어지지 않으면 goal 이 -1 이다.
func (g *Graph) shortest(sources, destinations map[int]float64) (goal int, from map[int]int) {
	distance := map[int]float64{}
	from = map[int]int{}
	pending := &queue{}
	for i, meters := range sources {
		distance[i] = meters * snapPenalty
		from[i] = -1
		heap.Push(pending, item{i, distance[i]})
	}
	goal, best := -1, math.Inf(1)
	done := map[int]bool{}
	for pending.Len() > 0 {
		current := heap.Pop(pending).(item)
		if done[current.vertex] {
			continue
		}
		done[current.vertex] = true
		if current.cost >= best {
			break
		}
		if meters, ok := destinations[current.vertex]; ok && current.cost+meters*snapPenalty < best {
			goal, best = current.vertex, current.cost+meters*snapPenalty
		}
		for _, edge := range g.adjacency[current.vertex] {
			cost := current.cost + edge.meters
			if old, ok := distance[edge.to]; !ok || cost < old {
				distance[edge.to] = cost
				from[edge.to] = current.vertex
				heap.Push(pending, item{edge.to, cost})
			}
		}
	}
	return goal, from
}

type item struct {
	vertex int
	cost   float64
}

type queue []item

func (q queue) Len() int { return len(q) }
func (q queue) Less(i, j int) bool {
	return q[i].cost < q[j].cost || (q[i].cost == q[j].cost && q[i].vertex < q[j].vertex) // 같은 비용이면 정점 번호순(빌드마다 같은 결과)
}
func (q queue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)   { *q = append(*q, x.(item)) }
func (q *queue) Pop() any {
	old := *q
	current := old[len(old)-1]
	*q = old[:len(old)-1]
	return current
}
