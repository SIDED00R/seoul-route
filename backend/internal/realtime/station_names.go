package realtime

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed station_names.json
var stationNamesJSON []byte

// apiStationNames 는 subwayId → 우리 역 기준명 → 실시간 API 의 역 이름. API 는 이름이 글자까지 같아야 열차를 준다.
// 두 이름이 같은 역은 넣지 않는다. 빠진 역은 otp/rail/check_station_names.py 가 찾는다.
var apiStationNames = mustParseStationNames(stationNamesJSON)

func mustParseStationNames(data []byte) map[string]map[string]string {
	var names map[string]map[string]string
	if err := json.Unmarshal(data, &names); err != nil {
		panic("station_names.json: " + err.Error())
	}
	return names
}

func apiStationName(subwayID, station string) string {
	if name, ok := apiStationNames[subwayID][station]; ok {
		return name
	}
	return station
}

// gtfsStationName 은 apiStationName 의 반대로, 실시간 API 의 역 이름을 우리 역 기준명으로 바꾼다.
func gtfsStationName(subwayID, station string) string {
	for name, apiName := range apiStationNames[subwayID] {
		if station == apiName || station == baseName(apiName) {
			return name
		}
	}
	return baseName(station)
}

// baseName 은 "서울(4호선)" → "서울", "신촌(경의중앙선)" → "신촌".
func baseName(name string) string {
	if i := strings.Index(name, "("); i >= 0 {
		name = name[:i]
	}
	return strings.TrimSpace(name)
}
