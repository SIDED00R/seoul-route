// Package stationdepth 는 지하철역 승강장이 지상에서 얼마나 깊은지 알려 준다. 앱이 기압으로 잰 깊이와 견줘 승강장에 내려갔는지
// 판정한다.
package stationdepth

import (
	_ "embed"
	"encoding/csv"
	"strconv"
	"strings"
)

// platformsCSV 는 역 이름(GTFS 부모역), 노선, 승강장 깊이(m, 서울교통공사 역사 심도 정보의 승강장기준 깊이)다. 지상보다 높은 승강장은
// 음수이고, 역의 일부 노선만 자료에 있으면 없는 노선은 깊이가 빈 행이다.
//
//go:embed platforms.csv
var platformsCSV string

var depths = mustParseDepths(platformsCSV)

// Depths 는 한 역의 승강장 깊이(m)다. Complete 는 그 역의 모든 노선이 자료에 있다는 뜻이다.
type Depths struct {
	Meters   []float64
	Complete bool
}

// Of 는 stationName(GTFS 부모역 이름)의 승강장 깊이다. 자료에 없는 역은 빈 값이다.
func Of(stationName string) Depths { return depths[stationName] }

func mustParseDepths(data string) map[string]Depths {
	rows, err := csv.NewReader(strings.NewReader(data)).ReadAll()
	if err != nil {
		panic("platforms.csv: " + err.Error())
	}
	parsed := map[string]Depths{}
	for _, row := range rows[1:] {
		station, ok := parsed[row[0]]
		if !ok {
			station.Complete = true
		}
		if row[2] == "" {
			station.Complete = false
		} else {
			meters, err := strconv.ParseFloat(row[2], 64)
			if err != nil {
				panic("platforms.csv " + row[0] + ": " + err.Error())
			}
			station.Meters = append(station.Meters, meters)
		}
		parsed[row[0]] = station
	}
	return parsed
}
