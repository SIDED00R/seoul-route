// Package railpattern 은 지하철·철도 열차가 서는 역의 순서, 역 사이 소요 시간, 승강장 번호를 찾는다.
// 자료는 otp/rail/rail_patterns.py 가 GTFS 와 OSM 으로 만든 JSON 파일이다.
package railpattern

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
)

// directionSpan 은 같은 방면인지 볼 때 역에서 앞으로 살피는 역 수다. 2호선 순환(43역)을 반대로 도는 열차를 같은 방면으로
// 보지 않도록 절반보다 작게 둔다.
const directionSpan = 15

// pattern 은 정차역이 같은 열차 묶음이다. Seconds 는 첫 역 출발부터 각 역 도착까지, Platforms 는 역별 승강장 번호
// (모르면 빈 문자열)이고 번호를 하나도 모르면 비어 있다.
type pattern struct {
	Line      string   `json:"line"`
	Express   bool     `json:"express"`
	Stations  []string `json:"stations"`
	Seconds   []int    `json:"seconds"`
	Platforms []string `json:"platforms"`
}

// Index 는 노선 → 운행 순서, GTFS trip_id → 운행 순서다.
type Index struct {
	byLine map[string][]pattern
	byTrip map[string]pattern
}

// Load 는 otp/rail/rail_patterns.py 가 저장한 JSON 을 읽는다.
func Load(path string) (*Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parse(data)
}

func parse(data []byte) (*Index, error) {
	var file struct {
		Patterns []pattern      `json:"patterns"`
		Trips    map[string]int `json:"trips"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	index := &Index{byLine: map[string][]pattern{}, byTrip: make(map[string]pattern, len(file.Trips))}
	for _, item := range file.Patterns {
		index.byLine[item.Line] = append(index.byLine[item.Line], item)
	}
	for trip, number := range file.Trips {
		if number >= 0 && number < len(file.Patterns) {
			index.byTrip[trip] = file.Patterns[number]
		}
	}
	return index, nil
}

// Len 은 자료가 있는 열차 수.
func (ix *Index) Len() int { return len(ix.byTrip) }

// Platform 은 열차 tripID 가 station 에서 서는 승강장 번호다. 모르면 "".
func (ix *Index) Platform(tripID, station string) string {
	trip := ix.byTrip[tripID]
	return trip.platform(slices.Index(trip.Stations, NormalizeStation(station)))
}

// Express 는 열차 tripID 가 급행인지다. 모르는 열차면 두 번째 값이 false.
func (ix *Index) Express(tripID string) (express, known bool) {
	trip, known := ix.byTrip[tripID]
	return trip.Express, known
}

// StationsAfter 는 열차 tripID 가 station 뒤에 서는 역 이름이다. 순환선이면 종착역 뒤에 이어 달리는 역까지 넣는다. 더 가지
// 않거나 모르는 열차면 비어 있다.
func (ix *Index) StationsAfter(tripID, station string) []string {
	trip := ix.byTrip[tripID]
	name := NormalizeStation(station)
	for i := len(trip.Stations) - 1; i >= 0; i-- { // 순환 열차는 같은 역에 두 번 선다
		if trip.Stations[i] == name {
			return slices.Concat(trip.Stations[i+1:], ix.stationsPastTerminal(trip))
		}
	}
	return nil
}

// stationsPastTerminal 은 열차가 종착역에서 같은 방향으로 이어 달리며 서는 역이다. GTFS 는 순환 운행을 2호선 성수, 6호선
// 응암에서 끊지만 열차는 계속 간다. 종착역에서 차고로 들어가는 열차는 가려내지 못한다. 이어 달리지 않으면 nil.
func (ix *Index) stationsPastTerminal(arriving pattern) []string {
	last := len(arriving.Stations) - 1
	if last < 1 {
		return nil
	}
	terminal, previous := arriving.Stations[last], arriving.Stations[last-1]
	for _, item := range ix.byLine[arriving.Line] {
		if item.Stations[0] != terminal || !slices.Contains(item.Stations[1:], terminal) {
			continue
		}
		// 바로 previous 로 가면 되돌아가는 열차이고, previous 를 지나지 않으면 지선에서 온 열차다.
		if item.Stations[1] != previous && slices.Contains(item.Stations, previous) {
			return item.Stations[1:]
		}
	}
	return nil
}

// SameDirection 은 station 에서 first 와 second 가 같은 방면인지. 급행의 다음 역(second)과 실시간 도착정보가 주는 완행의
// 다음 역(first)처럼 이름이 달라도 한 열차가 둘 다 지나가면 같은 방면이다.
func (ix *Index) SameDirection(line, station, first, second string) bool {
	station, first, second = NormalizeStation(station), NormalizeStation(first), NormalizeStation(second)
	if first == second {
		return true
	}
	for _, item := range ix.byLine[line] {
		for i, name := range item.Stations {
			if name != station {
				continue
			}
			ahead := item.Stations[i+1 : min(i+1+directionSpan, len(item.Stations))]
			// 6호선 응암처럼 두 번 서는 역은 다시 설 때 다른 방면으로 떠난다.
			if again := slices.Index(ahead, station); again >= 0 {
				ahead = ahead[:again]
			}
			if slices.Contains(ahead, first) && slices.Contains(ahead, second) {
				return true
			}
		}
	}
	return false
}

// Train 은 실시간 도착정보로 아는 열차 하나다. Station 에서 Next 방면으로 떠나 Destination 이 종착이다.
type Train struct {
	Line, Station, Next, Destination string
	Location                         string // 열차가 지금 있는 역. 모르면 ""
	Express                          bool
}

// Service 는 Train 을 운행 순서에서 찾아 알아낸 것이다. Platform 은 Train.Station 에서 서는 승강장 번호이고 모르거나 갈리면 "".
type Service struct {
	Stops    bool // 물어본 역에 선다
	Express  bool
	Platform string
}

// FindService 는 train 이 target 에 서는지, 급행인지, 몇 번 승강장에 서는지 찾는다. 자료에 없는 열차는 선다고 본다.
func (ix *Index) FindService(train Train, target string) Service {
	candidates := ix.matches(train)
	if len(candidates) == 0 {
		return Service{Stops: true, Express: train.Express}
	}
	target = NormalizeStation(target)
	first := candidates[0]
	service := Service{Express: first.Express, Platform: first.platform(first.at)}
	for _, candidate := range candidates {
		if slices.Contains(candidate.Stations[candidate.at+1:], target) ||
			slices.Contains(ix.stationsPastTerminal(candidate.pattern), target) {
			service.Stops = true
		}
		if candidate.platform(candidate.at) != service.Platform {
			service.Platform = ""
		}
	}
	return service
}

type match struct {
	pattern
	at int // Stations 에서 열차가 지금 다가오는 역의 자리
}

// matches 는 train 과 종착역, 방면, 급행 여부, 지나온 역이 맞는 운행 순서다. 실시간 도착정보가 급행을 일반으로 주기도
// 해서(실측), 급행 여부가 맞는 것이 없으면 그 조건은 뺀다.
func (ix *Index) matches(train Train) []match {
	station, destination := NormalizeStation(train.Station), NormalizeStation(train.Destination)
	next := NormalizeStation(train.Next)
	var same, other []match
	for _, item := range ix.byLine[train.Line] {
		last := len(item.Stations) - 1
		if item.Stations[last] != destination {
			continue
		}
		for at, name := range item.Stations[:last] {
			if name != station || !ix.SameDirection(train.Line, station, next, item.Stations[at+1]) {
				continue
			}
			if item.Express == train.Express {
				same = append(same, match{item, at})
			} else {
				other = append(other, match{item, at})
			}
		}
	}
	if len(same) == 0 {
		same = other
	}
	return ix.keepPassed(same, NormalizeStation(train.Location))
}

// keepPassed 는 열차가 지금 있는 역 location 을 지나온 운행 순서만 남긴다. 구로처럼 갈라진 선로가 모이거나 시발 열차가 있는
// 역에서는 어디서 오는지에 따라 승강장이 다르다. 남는 것이 없으면 그대로 돌려준다.
func (ix *Index) keepPassed(candidates []match, location string) []match {
	var passed []match
	for _, candidate := range candidates {
		if ix.passes(candidate, location) {
			passed = append(passed, candidate)
		}
	}
	if len(passed) == 0 {
		return candidates
	}
	return passed
}

// passes 는 location 에 있는 열차가 candidate 일 수 있는지. 급행은 서지 않고 지나는 역에 있을 수 있어 그 방면이면 맞다고
// 본다. 이미 다가오던 역에 서 있으면 어디서 왔는지 알 수 없으므로 false.
func (ix *Index) passes(candidate match, location string) bool {
	stops := candidate.Stations[:candidate.at]
	if slices.Contains(stops, location) {
		return true
	}
	if !candidate.Express || location == candidate.Stations[candidate.at] {
		return false
	}
	for i, stop := range stops {
		if ix.SameDirection(candidate.Line, stop, location, candidate.Stations[i+1]) {
			return true
		}
	}
	return false
}

// TravelSeconds 는 line 열차가 from 을 떠나 to 에 닿을 때까지의 초다. 급행 여부가 같은 열차를 먼저 본다. 두 역을 차례로
// 지나는 열차가 없으면 false.
func (ix *Index) TravelSeconds(line, from, to string, express bool) (int, bool) {
	from, to = NormalizeStation(from), NormalizeStation(to)
	seconds, found := 0, false
	for _, item := range ix.byLine[line] {
		i, j := slices.Index(item.Stations, from), slices.Index(item.Stations, to)
		if i < 0 || j <= i || len(item.Seconds) <= j {
			continue
		}
		seconds, found = item.Seconds[j]-item.Seconds[i], true
		if item.Express == express {
			break
		}
	}
	return seconds, found
}

func (p pattern) platform(i int) string {
	if i < 0 || i >= len(p.Platforms) {
		return ""
	}
	return p.Platforms[i]
}

// NormalizeStation 은 "사당(4호선)", "서울역" 처럼 괄호나 끝의 "역" 이 붙은 이름을 비교용으로 맞춘다.
func NormalizeStation(name string) string {
	name, _, _ = strings.Cut(name, "(")
	name = strings.TrimSpace(name)
	if runes := []rune(name); len(runes) > 2 && runes[len(runes)-1] == '역' {
		return string(runes[:len(runes)-1])
	}
	return name
}
