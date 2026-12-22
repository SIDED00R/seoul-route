package build

import (
	"sort"
	"strconv"
	"strings"
)

// 서울교통공사 시각표는 순환 열차(2호선 성수, 6호선 응암)를 회차역에서 도착 trip 과 출발 trip 으로 끊는다. 같은 열차가 같은
// 방향으로 계속 가므로 두 trip 을 같은 block_id 로 묶는다. OTP 는 같은 block 의 이어지는 trip 을 내리지 않고 계속 타는
// 것(interline, stay-seated)으로 본다.

// loopBlockMaxGapSeconds: 회차역 도착과 이어지는 출발 사이 최대 간격. 근거로 쓴 간격 분포는 docs/gtfs-generator.md 에 있고,
// 시각표를 새로 받으면 다시 잰다.
const loopBlockMaxGapSeconds = 180

// loopTurn 은 노선의 회차역과, 회차역으로 들어온 직전 역 → 같은 방향으로 이어지는 다음 역.
type loopTurn struct {
	station string
	next    map[string]string
}

// loopTurns 는 route_id → 회차 규칙.
var loopTurns = map[string]loopTurn{
	"M_2": {"성수", map[string]string{"뚝섬": "건대입구", "건대입구": "뚝섬"}},
	"M_6": {"응암", map[string]string{"새절": "역촌"}},
}

type loopStatistics struct {
	Links    int // 이어 붙인 trip 쌍
	Blocks   int // block_id 수
	Unpaired int // 본선으로 회차역에 도착했지만 이어지는 출발이 없는 trip
}

type loopEnd struct {
	trip, route, service, via string // via: 도착은 직전 역, 출발은 다음 역
	seconds                   int
}

// loopBlocks 는 loopTurns 에 있는 노선의 trip 중 회차역에서 이어지는 것에 block_id 를 붙인다. trips 는
// [route_id, service_id, trip_id, …], stopTimes 는 [trip_id, arrival, departure, stop_id, …] 행(trip 안에서 정차 순),
// stopName 은 stop_id → 역 이름("성수(2호선)"). 반환은 trip_id → block_id.
func loopBlocks(trips, stopTimes [][]string, stopName map[string]string) (map[string]string, loopStatistics) {
	arrivals, departures := loopEnds(trips, stopTimes, stopName)
	next, used, statistics := linkLoopTrips(arrivals, departures)
	blocks := map[string]string{}
	var heads []string
	for tripID := range next {
		if !used[tripID] { // 다른 trip 에서 이어지지 않은 trip 이 묶음의 시작
			heads = append(heads, tripID)
		}
	}
	sort.Strings(heads)
	for _, head := range heads {
		id := "B_" + head
		for tripID := head; tripID != ""; tripID = next[tripID] {
			blocks[tripID] = id
		}
		statistics.Blocks++
	}
	return blocks, statistics
}

// loopEnds 는 회차역에서 끝나는 trip(도착)과 회차역에서 시작하는 trip(출발) 가운데 이웃 역이 loopTurns 와 맞는 것을
// 시각순으로 돌려준다.
func loopEnds(trips, stopTimes [][]string, stopName map[string]string) (arrivals, departures []loopEnd) {
	route := map[string]string{}
	service := map[string]string{}
	for _, trip := range trips {
		if _, ok := loopTurns[trip[0]]; ok {
			route[trip[2]], service[trip[2]] = trip[0], trip[1]
		}
	}
	rowsByTrip := map[string][][]string{}
	for _, stopTime := range stopTimes {
		if _, ok := route[stopTime[0]]; ok {
			rowsByTrip[stopTime[0]] = append(rowsByTrip[stopTime[0]], stopTime)
		}
	}
	base := func(stopID string) string { return baseName(stopName[stopID]) }
	for trip, rows := range rowsByTrip {
		if len(rows) < 2 {
			continue
		}
		turn := loopTurns[route[trip]]
		last, previous := rows[len(rows)-1], rows[len(rows)-2]
		if base(last[3]) == turn.station && turn.next[base(previous[3])] != "" {
			if seconds, ok := parseGTFSSeconds(last[1]); ok {
				arrivals = append(arrivals, loopEnd{trip, route[trip], service[trip], base(previous[3]), seconds})
			}
		}
		first, next := rows[0], rows[1]
		if base(first[3]) == turn.station && isLoopNext(turn, base(next[3])) {
			if seconds, ok := parseGTFSSeconds(first[2]); ok {
				departures = append(departures, loopEnd{trip, route[trip], service[trip], base(next[3]), seconds})
			}
		}
	}
	sortLoopEnds(arrivals)
	sortLoopEnds(departures)
	return arrivals, departures
}

// sortLoopEnds 는 시각순으로, 시각이 같으면 trip 순으로 정렬한다.
func sortLoopEnds(ends []loopEnd) {
	sort.Slice(ends, func(i, j int) bool {
		if ends[i].seconds != ends[j].seconds {
			return ends[i].seconds < ends[j].seconds
		}
		return ends[i].trip < ends[j].trip
	})
}

// linkLoopTrips 는 도착마다 같은 노선·요일에서 loopBlockMaxGapSeconds 안에 이어지는 첫 출발을 짝짓는다. next 는 도착
// trip → 이어지는 출발 trip, used 는 앞 trip 에서 이어진 출발 trip 이다. 두 입력은 시각순이어야 한다. 짝이 없는 도착은
// 차량기지 입고로 보고 묶지 않는다.
func linkLoopTrips(
	arrivals, departures []loopEnd,
) (next map[string]string, used map[string]bool, statistics loopStatistics) {
	next = map[string]string{}
	used = map[string]bool{}
	for _, first := range arrivals {
		want := loopTurns[first.route].next[first.via]
		found := false
		for _, departure := range departures {
			if departure.seconds < first.seconds {
				continue
			}
			if departure.seconds-first.seconds > loopBlockMaxGapSeconds {
				break
			}
			if !used[departure.trip] && departure.route == first.route && departure.service == first.service &&
				departure.via == want {
				next[first.trip], used[departure.trip], found = departure.trip, true, true
				statistics.Links++
				break
			}
		}
		if !found {
			statistics.Unpaired++
		}
	}
	return next, used, statistics
}

// isLoopNext 는 name 이 회차역 뒤에 이어지는 다음 역(loopTurn.next 의 값)인지.
func isLoopNext(turn loopTurn, name string) bool {
	for _, nextName := range turn.next {
		if nextName == name {
			return true
		}
	}
	return false
}

// parseGTFSSeconds 는 GTFS 시각("25:03:30")을 초로 읽는다.
func parseGTFSSeconds(text string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(text), ":")
	if len(parts) != 3 {
		return 0, false
	}
	hours, err1 := strconv.Atoi(parts[0])
	minutes, err2 := strconv.Atoi(parts[1])
	x, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	return hours*3600 + minutes*60 + x, true
}
