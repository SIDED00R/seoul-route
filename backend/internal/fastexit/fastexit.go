// Package fastexit 은 지하철 하차역에서 계단·상행 에스컬레이터와 갈아타는 통로가 어느 칸-문 앞에 있는지 찾는다.
// 자료는 cmd/fastexit 이 받아 둔 「서울교통공사_빠른하차정보」(1~8호선)와 에스컬레이터 설치현황 JSON 파일,
// otp/fetch_fast_transfers.py 가 받아 둔 빠른 환승 JSON 파일이다.
package fastexit

import (
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"
)

// renamed 는 새 역 이름 → 옛 이름. 자료와 GTFS 가 서로 다른 이름을 써도 같은 역으로 본다. 이수(7호선)는 GTFS 가 환승역
// 이름 총신대입구를 쓴다.
var renamed = map[string]string{"불암산": "당고개", "자양": "뚝섬유원지", "이수": "총신대입구"}

// facilityOrder 는 응답에 싣는 설비와 표시 순서다.
// "환승통로 …" 는 그 설비가 환승 통로로 이어질 때 쓰는 이름이다.
var facilityOrder = []string{"에스컬레이터", "계단", "환승통로 에스컬레이터", "환승통로 계단"}

// exitRow 는 API 의 한 행: 한 역·한 방향의 설비 하나.
type exitRow struct {
	Line           string `json:"lineNm"`           // "2호선"
	Station        string `json:"stnNm"`            // "사당", "서울역"
	Side           string `json:"upbdnbSe"`         // 상행·하행
	Toward         string `json:"drtnInfo"`         // 그 방향 열차가 향하는 다음 역(방면)
	Door           string `json:"qckgffVhclDoorNo"` // 칸-문 "3-3". 값이 없으면 "NA-NA", 두 문 사이면 "3-2,3-3 사이"
	Facility       string `json:"plfmCmgFac"`       // 계단·에스컬레이터·엘리베이터
	ElevatorNumber string `json:"elvtrNo"`          // 승강기번호. 에스컬레이터는 이 번호로 운행방향을 찾는다
	Position       string `json:"facPstnNm"`        // 설비 위치 설명. "환승통로(…)" 로 시작하면 환승 통로로 이어진다
}

// Facility 는 한 설비 종류와 그 앞 칸-문 목록(앞 칸부터).
type Facility struct {
	Name  string   `json:"facility"`
	Doors []string `json:"doors"`
}

// Index 는 (노선, 역) → 행. escalators 는 승강기번호 → 에스컬레이터(운행방향). 비어 있으면 에스컬레이터를 싣지 않는다.
type Index struct {
	rows       map[[2]string][]exitRow
	escalators map[string]escalatorRow
}

// Load 는 cmd/fastexit 이 저장한 두 JSON(빠른하차 행 배열, 에스컬레이터 행 배열)을 읽는다. 에스컬레이터 파일이
// 없으면 계단만 싣는다.
func Load(path, escalatorPath string) (*Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []exitRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	escalators, err := loadEscalators(escalatorPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return newIndex(rows, escalators), nil
}

// newIndex 는 빠른하차 행과 에스컬레이터 운행방향표로 색인을 만든다.
func newIndex(rows []exitRow, escalators map[string]escalatorRow) *Index {
	index := &Index{rows: map[[2]string][]exitRow{}, escalators: escalators}
	for _, row := range rows {
		pair := [2]string{strings.TrimSpace(row.Line), normalizeStationName(row.Station)}
		index.rows[pair] = append(index.rows[pair], row)
	}
	return index
}

// Len 은 자료가 있는 (노선, 역) 수.
func (ix *Index) Len() int { return len(ix.rows) }

// Lookup 은 line("4호선") 열차로 previousStop 을 지나 station 에 내릴 때의 설비별 칸-문을 돌려준다. 승강장 방향은
// previousStop 쪽으로 가는 방향의 반대편으로 정한다. 역이 자료에 없거나 방향을 정할 수 없으면 nil.
func (ix *Index) Lookup(line, station, previousStop string) []Facility {
	rows := ix.rows[[2]string{strings.TrimSpace(line), normalizeStationName(station)}]
	previous := normalizeStationName(previousStop)
	back := "" // previousStop 으로 가는 방향(상행·하행)
	for _, row := range rows {
		if previous != "" && normalizeStationName(row.Toward) == previous {
			back = row.Side
			break
		}
	}
	if back == "" {
		return nil
	}
	doors := map[string][]string{}
	for _, row := range rows {
		door := strings.TrimSpace(row.Door)
		if row.Side == back || door == "" || strings.HasPrefix(door, "NA") {
			continue
		}
		name, ok := ix.facilityName(row)
		if !ok {
			continue
		}
		if !contains(doors[name], door) {
			doors[name] = append(doors[name], door)
		}
	}
	var out []Facility
	for _, name := range facilityOrder {
		if doorList := doors[name]; len(doorList) > 0 {
			sort.SliceStable(doorList, func(i, j int) bool { return doorKey(doorList[i]) < doorKey(doorList[j]) })
			out = append(out, Facility{Name: name, Doors: doorList})
		}
	}
	return out
}

// facilityName 은 이 행을 어떤 이름으로 실을지. 에스컬레이터는 올라가는 것만 싣고(내릴 때 쓰는 안내다), 운행방향을
// 모르면 싣지 않는다. 환승 통로로 이어지는 설비는 "환승통로 …" 로 따로 묶는다.
func (ix *Index) facilityName(row exitRow) (string, bool) {
	name := strings.TrimSpace(row.Facility)
	transfer := strings.HasPrefix(strings.TrimSpace(row.Position), "환승통로")
	if name == "에스컬레이터" {
		escalator, ok := ix.escalators[strings.TrimSpace(row.ElevatorNumber)]
		if !ok || !escalator.goesUp() {
			return "", false
		}
		transfer = transfer || escalator.transfer()
	}
	if transfer {
		name = "환승통로 " + name
	}
	return name, true
}

// normalizeStationName 은 역 이름을 비교용으로 맞춘다: 괄호 뒤("사당(4호선)")와 끝의 "역"("서울역")을 떼고, 바뀐 이름은 옛 이름으로.
func normalizeStationName(name string) string {
	if i := strings.Index(name, "("); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	if runes := []rune(name); len(runes) > 2 && runes[len(runes)-1] == '역' {
		name = string(runes[:len(runes)-1])
	}
	if old, ok := renamed[name]; ok {
		return old
	}
	return name
}

// doorKey 는 "3-2" → 32. 첫 칸-문만 본다("3-2,3-3 사이" → 32).
func doorKey(doorLabel string) int {
	car, door, _ := strings.Cut(doorLabel, "-")
	carNumber, _ := strconv.Atoi(strings.TrimSpace(car)) // 정렬에만 쓰므로 못 읽은 것은 맨 앞에 둔다
	doorNumber := 0
	for _, character := range door {
		if character < '0' || character > '9' {
			break
		}
		doorNumber = doorNumber*10 + int(character-'0')
	}
	return carNumber*10 + doorNumber
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
