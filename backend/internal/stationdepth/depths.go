// Package stationdepth 는 지하철역 승강장이 지상에서 얼마나 깊은지 알려 준다. 앱이 기압으로 잰 깊이와 견줘 승강장에 있는지
// 판정한다.
package stationdepth

import (
	_ "embed"
	"encoding/csv"
	"strconv"
	"strings"
)

// platformsCSV 는 역 이름(GTFS 부모역), 노선, 승강장 깊이(m, 지상보다 높으면 음수, 공개되지 않았으면 빈칸), 지하 여부(1·0)다.
// 노선마다 지면 높이가 크게 다른 역은 한 승강장이 여러 행이다. otp/rail/fetch_platform_depths.py 가 만든다.
//
//go:embed platforms.csv
var platformsCSV string

var depths = mustParseDepths(platformsCSV)

// Depths 는 한 역의 승강장 깊이(m)다. UnknownUnderground 와 UnknownSurface 는 깊이를 모르는 지하 승강장과 지상(고가 포함)
// 승강장이 더 있다는 뜻이다.
type Depths struct {
	Meters             []float64
	UnknownUnderground bool
	UnknownSurface     bool
}

// Of 는 stationName(GTFS 부모역 이름)의 승강장 깊이다. 자료에 없는 역은 지하에도 지상에도 모르는 승강장이 있다고 본다.
func Of(stationName string) Depths {
	if station, ok := depths[stationName]; ok {
		return station
	}
	return Depths{UnknownUnderground: true, UnknownSurface: true}
}

func mustParseDepths(data string) map[string]Depths {
	rows, err := csv.NewReader(strings.NewReader(data)).ReadAll()
	if err != nil {
		panic("platforms.csv: " + err.Error())
	}
	parsed := map[string]Depths{}
	for _, row := range rows[1:] {
		station := parsed[row[0]]
		switch {
		case row[2] != "":
			meters, err := strconv.ParseFloat(row[2], 64)
			if err != nil {
				panic("platforms.csv " + row[0] + ": " + err.Error())
			}
			station.Meters = append(station.Meters, meters)
		case row[3] == "1":
			station.UnknownUnderground = true
		default:
			station.UnknownSurface = true
		}
		parsed[row[0]] = station
	}
	return parsed
}
