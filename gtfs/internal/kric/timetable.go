// Package kric 는 레일포털(KRIC) Open API 로 받은 코레일·민자 노선의 역별 시각표(otp/fetch_kric_timetable.py 산출)를
// 읽어 열차 단위로 묶는다. 파일 두 개: kric-stations.csv(노선별 역 순서·좌표), kric-timetable.csv(역별·요일별 정차).
package kric

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
)

// lateNightHour 미만의 시각은 전날 운행의 심야로 본다.
const lateNightHour = 3

type Station struct {
	Code      string // 레일포털 역 코드(예 K114). 파일럿 stop_id 와는 무관하다
	Name      string
	Order     int // 노선 안 역 순서(stinConsOrdr)
	Latitude  float64
	Longitude float64
}

// Line 은 파일럿 route_id 의 노선 코드(RR_ACC1_S-1-<코드>-…, Timetable.Lines 의 키) 하나에 대응한다.
type Line struct {
	Operator    string // 운영기관 코드(KR 코레일, AR 공항철도, DX 신분당 …)
	Name        string // 레일포털 노선명(경의중앙 …)
	Stations    []Station
	HasSaturday bool // 토요일(dayCd 7) 시각표가 있는지. 없으면 휴일 시각표를 토·일에 쓴다
}

// StopTime 의 시각은 "HH:MM:SS". 자정 이후(00~02시대)는 같은 운행일의 심야라 24 를 더해 "24:xx:xx" 로 둔다.
type StopTime struct {
	Code      string
	Arrival   string // 기점은 빈 문자열
	Departure string // 종점은 빈 문자열
}

type Train struct {
	Line     string // 파일럿 노선 코드
	Day      string // 8 평일 / 7 토 / 9 휴일
	No       string
	Terminal string // 종점 역 코드
	Stops    []StopTime
}

type Timetable struct {
	Lines          map[string]*Line // 파일럿 노선 코드 → 노선
	Trains         []Train          // (Line, Day, No) 순
	DuplicateCount int              // 같은 열차가 같은 역에 두 번 있는 행(뒤 것을 버림)
}

// Load 는 두 CSV 를 읽는다. 역 파일이 있어야 노선이 생기고, 그 노선의 시각표 행만 받는다.
func Load(stationsPath, timetablePath string) (*Timetable, error) {
	timetable := &Timetable{Lines: map[string]*Line{}}
	if err := timetable.loadStations(stationsPath); err != nil {
		return nil, err
	}
	if err := timetable.loadTrains(timetablePath); err != nil {
		return nil, err
	}
	return timetable, nil
}

// loadStations 는 역 CSV 로 노선과 그 역들을 채운다. 역은 노선 안 순서로 정렬한다.
func (tt *Timetable) loadStations(path string) error {
	stationRows, err := readCSV(path,
		[]string{"line", "opr", "ln_cd", "ln_name", "stin_cd", "order", "name", "lat", "lon"})
	if err != nil {
		return err
	}
	for _, row := range stationRows {
		line := tt.Lines[row["line"]]
		if line == nil {
			line = &Line{Operator: row["opr"], Name: row["ln_name"]}
			tt.Lines[row["line"]] = line
		}
		order, _ := strconv.Atoi(row["order"])
		latitude, _ := strconv.ParseFloat(row["lat"], 64)
		longitude, _ := strconv.ParseFloat(row["lon"], 64)
		line.Stations = append(line.Stations,
			Station{Code: row["stin_cd"], Name: row["name"], Order: order, Latitude: latitude, Longitude: longitude})
	}
	for _, line := range tt.Lines {
		sort.Slice(line.Stations, func(i, j int) bool { return line.Stations[i].Order < line.Stations[j].Order })
	}
	return nil
}

// loadTrains 는 시각표 CSV 를 열차(노선·요일·열차번호)별로 묶어 (Line, Day, No) 순으로 담는다. 정차는 시각순이다.
func (tt *Timetable) loadTrains(path string) error {
	timetableRows, err := readCSV(path, []string{"line", "day", "trn_no", "stin_cd", "arv", "dep", "org", "tmn"})
	if err != nil {
		return err
	}
	trains := map[trainKey]*Train{}
	seen := map[trainKey]map[string]bool{}
	var order []trainKey
	for _, row := range timetableRows {
		line := tt.Lines[row["line"]]
		if line == nil {
			continue
		}
		if row["day"] == "7" {
			line.HasSaturday = true
		}
		key := trainKey{row["line"], row["day"], row["trn_no"]}
		train := trains[key]
		if train == nil {
			train = &Train{Line: key.line, Day: key.day, No: key.no, Terminal: row["tmn"]}
			trains[key] = train
			seen[key] = map[string]bool{}
			order = append(order, key)
		}
		if seen[key][row["stin_cd"]] {
			tt.DuplicateCount++
			continue
		}
		seen[key][row["stin_cd"]] = true
		stopTime := StopTime{Code: row["stin_cd"], Arrival: formatGTFSTime(row["arv"]), Departure: formatGTFSTime(row["dep"])}
		train.Stops = append(train.Stops, stopTime)
	}
	sortTrainKeys(order)
	for _, key := range order {
		train := trains[key]
		sort.SliceStable(train.Stops, func(i, j int) bool { return timeKey(train.Stops[i]) < timeKey(train.Stops[j]) })
		tt.Trains = append(tt.Trains, *train)
	}
	return nil
}

// trainKey 는 열차 하나를 가리키는 노선·요일·열차번호다.
type trainKey struct{ line, day, no string }

func sortTrainKeys(order []trainKey) {
	sort.Slice(order, func(i, j int) bool {
		first, second := order[i], order[j]
		if first.line != second.line {
			return first.line < second.line
		}
		if first.day != second.day {
			return first.day < second.day
		}
		return first.no < second.no
	})
}

// formatGTFSTime: "050100" → "05:01:00", "" → "", "001730"(자정 이후) → "24:17:30".
func formatGTFSTime(text string) string {
	if len(text) != 6 {
		return ""
	}
	hours, err := strconv.Atoi(text[:2])
	if err != nil {
		return ""
	}
	if hours < lateNightHour {
		hours += 24
	}
	return fmt.Sprintf("%02d:%s:%s", hours, text[2:4], text[4:6])
}

// timeKey: 출발시각, 종점(출발 없음)은 도착시각. 문자열 비교로 충분하다("24:xx" 가 "23:xx" 뒤).
func timeKey(stopTime StopTime) string {
	if stopTime.Departure != "" {
		return stopTime.Departure
	}
	return stopTime.Arrival
}

func readCSV(path string, columns []string) ([]map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: 헤더 없음: %w", path, err)
	}
	index := map[string]int{}
	for i, name := range header {
		index[name] = i
	}
	for _, column := range columns {
		if _, ok := index[column]; !ok {
			return nil, fmt.Errorf("%s: %s 열 없음", path, column)
		}
	}
	var out []map[string]string
	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		row := map[string]string{}
		for _, column := range columns {
			row[column] = record[index[column]]
		}
		out = append(out, row)
	}
	return out, nil
}
