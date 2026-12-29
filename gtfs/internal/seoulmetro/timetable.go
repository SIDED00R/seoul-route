// Package seoulmetro 는 공공데이터포털 "서울교통공사_서울 도시철도 열차운행시각표"(1~9호선, 요일별, 열차코드 포함)를
// 읽어 열차 단위로 묶는다. 파일은 otp/rail/fetch_metro_timetable.py 가 내려받아 UTF-8 로 저장한다.
package seoulmetro

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
)

var columns = []string{"호선", "역사코드", "역사명", "주중주말", "방향", "급행여부", "열차코드", "열차도착시간", "열차출발시간",
	"도착역"}

// StopTime 은 한 열차의 한 정차. Arrival 은 기점에서, Departure 는 종점에서 빈 문자열. 시각은 "HH:MM:SS", 자정 넘김은 "24:xx:xx".
type StopTime struct {
	Code      string // 역사코드(4자리, 국가교통DB 파일럿 stop_id 뒷자리와 같다)
	Name      string
	Arrival   string
	Departure string
}

// Train 은 (호선, 요일, 열차코드) 하나. Stops 는 시각순.
type Train struct {
	Line        string // "1".."9"
	Day         string // DAY(평일) / SAT(토) / END(일·공휴일)
	Code        string // 열차코드
	Direction   string // UP / DOWN / IN(2호선 내선) / OUT(외선)
	Express     bool
	Destination string
	Stops       []StopTime
}

type Timetable struct {
	Trains        []Train // (Line, Day, Code) 순으로 정렬
	PassingCount  int     // 급행 통과역 행(한쪽 시각만 "00:00:00")으로 뺀 정차
	NoTimeCount   int     // 도착·출발이 모두 결측("00:00:00" 포함)이라 뺀 정차
	DeadheadCount int     // 손님을 태우지 않는 회송으로 보고 뺀 열차
}

func blankZero(text string) string {
	if text == "00:00:00" {
		return ""
	}
	return text
}

// isDeadhead 는 급행이 아닌데 기점과 종점만 적힌 열차인지다. 원본은 회송을 따로 표시하지 않는다. 5호선 평일의 59로 시작하는
// 열차코드가 모두 이 모양이고, 강동에서 되짚어야 갈 수 있는 둔촌동→상일동도 들어 있다.
func isDeadhead(train Train) bool {
	return !train.Express && len(train.Stops) == 2
}

// Load 는 CSV를 열차별로 묶고 정차 시각순으로 정렬한다. 회송은 뺀다.
func Load(path string) (*Timetable, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	buffered := bufio.NewReader(file)
	if data, _ := buffered.Peek(3); bytes.Equal(data, []byte("\xef\xbb\xbf")) { // BOM 뒤에 따옴표 필드가 오면 csv 가 파싱 오류를 낸다
		buffered.Discard(3)
	}
	reader := csv.NewReader(buffered)
	reader.ReuseRecord = true
	index, err := columnIndex(reader, path)
	if err != nil {
		return nil, err
	}
	out, err := readTrains(reader, index, path)
	if err != nil {
		return nil, err
	}
	trainCount := len(out.Trains)
	out.Trains = slices.DeleteFunc(out.Trains, isDeadhead)
	out.DeadheadCount = trainCount - len(out.Trains)
	sort.Slice(out.Trains, func(i, j int) bool {
		first, second := out.Trains[i], out.Trains[j]
		if first.Line != second.Line {
			return first.Line < second.Line
		}
		if first.Day != second.Day {
			return first.Day < second.Day
		}
		return first.Code < second.Code
	})
	return out, nil
}

// columnIndex 는 머리글 행을 읽어 열 이름 → 위치를 돌려준다. columns 의 열이 하나라도 없으면 오류다.
func columnIndex(reader *csv.Reader, path string) (map[string]int, error) {
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: 헤더 없음: %w", path, err)
	}
	index := map[string]int{}
	for i, name := range header {
		index[strings.TrimSpace(name)] = i
	}
	for _, column := range columns {
		if _, ok := index[column]; !ok {
			return nil, fmt.Errorf("%s: %s 열 없음", path, column)
		}
	}
	return index, nil
}

// readTrains 는 머리글 뒤 행을 열차(호선·요일·열차코드)별로 묶는다. 정차는 시각순이고 열차 순서는 정해져 있지 않다.
func readTrains(reader *csv.Reader, index map[string]int, path string) (*Timetable, error) {
	type trainKey struct{ line, day, code string }
	trains := map[trainKey]*Train{}
	out := &Timetable{}
	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		key := trainKey{record[index["호선"]], record[index["주중주말"]], record[index["열차코드"]]}
		train, ok := trains[key]
		if !ok {
			train = &Train{Line: key.line, Day: key.day, Code: key.code, Direction: record[index["방향"]],
				Express: record[index["급행여부"]] == "1", Destination: record[index["도착역"]]}
			trains[key] = train
		}
		// 급행에서 한쪽 시각만 00:00:00인 행은 통과역이다. 실제 자정은 24:00:00으로 기록된다.
		arrivalRaw, departureRaw := record[index["열차도착시간"]], record[index["열차출발시간"]]
		if train.Express && (arrivalRaw == "00:00:00") != (departureRaw == "00:00:00") {
			out.PassingCount++
			continue
		}
		stopTime := StopTime{Code: record[index["역사코드"]], Name: record[index["역사명"]],
			Arrival: blankZero(arrivalRaw), Departure: blankZero(departureRaw)}
		if stopTime.Arrival == "" && stopTime.Departure == "" {
			out.NoTimeCount++
			continue
		}
		train.Stops = append(train.Stops, stopTime)
	}
	for _, train := range trains {
		sort.SliceStable(train.Stops, func(i, j int) bool { return timeKey(train.Stops[i]) < timeKey(train.Stops[j]) })
		out.Trains = append(out.Trains, *train)
	}
	return out, nil
}

// timeKey: 출발시각, 종점(출발 없음)은 도착시각. "24:05:00" 이 "23:59:00" 뒤에 오도록 문자열 비교로 충분하다.
func timeKey(stopTime StopTime) string {
	if stopTime.Departure != "" {
		return stopTime.Departure
	}
	return stopTime.Arrival
}
