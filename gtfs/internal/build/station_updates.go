package build

import (
	"sort"
	"strings"
	"unicode"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
)

// newStationMaximumMeters: 레일포털 역이 같은 노선의 아는 역에서 이보다 멀거나 kricNearestMeters 안이면 좌표가 틀린 것으로
// 보고 넣지 않는다. 레일포털에 다른 도시 좌표가 적힌 역이 있었다(실측). 측정 없이 정한 값이라 "위치를 몰라 넣지 못한 역" 경고에
// 실제 새 역이 나오면 다시 정한다.
const newStationMaximumMeters = 15000.0

// addNewStations 는 레일포털 노선에서 열차가 서는 역 중 파일럿에 없는 역을 subway.Stops 와 그 노선의 후보 pilotStops 에
// 넣는다. 파일럿은 한 번 받은 파일이라 그 뒤에 생긴 역이 없다.
func addNewStations(subway *ktdb.Subway, timetable *kric.Timetable, pilotStops map[string][]pilotStop, report *Report) {
	served := map[[2]string]bool{} // (노선 코드, 역 코드)
	for _, train := range timetable.Trains {
		for _, stopTime := range train.Stops {
			served[[2]string{train.Line, stopTime.Code}] = true
		}
	}
	for _, code := range sortedLineCodes(timetable) {
		line := timetable.Lines[code]
		var missing []kric.Station
		for _, station := range line.Stations {
			if _, _, ok := matchPilotStop(station, line, pilotStops[code]); !ok && served[[2]string{code, station.Code}] {
				missing = append(missing, station)
			}
		}
		for _, station := range missing {
			label := station.Name + "(" + line.Name + ")"
			meters := nearestStopMeters(station, pilotStops[code])
			if meters < kricNearestMeters || meters > newStationMaximumMeters {
				report.UnplacedStations = append(report.UnplacedStations, label)
				continue
			}
			stop := pilotStop{ID: "RS_KRIC_" + code + "_" + station.Code, Name: pilotStationName(station.Name),
				Latitude: station.Latitude, Longitude: station.Longitude}
			pilotStops[code] = append(pilotStops[code], stop)
			subway.Stops = append(subway.Stops, ktdb.Row{"stop_id": stop.ID, "stop_name": stop.Name,
				"stop_lat": formatCoordinate(stop.Latitude), "stop_lon": formatCoordinate(stop.Longitude)})
			report.NewStations = append(report.NewStations, label)
		}
	}
}

// nearestStopMeters 는 station 에서 가장 가까운 stop 까지의 거리(m). stops 가 비면 아주 먼 값이다.
func nearestStopMeters(station kric.Station, stops []pilotStop) float64 {
	const farMeters = 1e9
	best := farMeters
	for _, stop := range stops {
		best = min(best, haversineMeters(station.Latitude, station.Longitude, stop.Latitude, stop.Longitude))
	}
	return best
}

// timetableStationNames 는 시각표에서 이름이 파일럿과 다를 수 있는 역의 stop_id → 시각표 이름이다. 레일포털 역은 이름이 달라
// 좌표로 붙인 것만 넣는다.
func timetableStationNames(sources sources, pilotStops map[string][]pilotStop) map[string]string {
	names := map[string]string{}
	if sources.useMetro {
		for _, train := range sources.metro.Trains {
			for _, stopTime := range train.Stops {
				names[metroStopPrefix+stopTime.Code] = stopTime.Name
			}
		}
	}
	if sources.useKRIC {
		for code, line := range sources.kricTimetable.Lines {
			for _, station := range line.Stations {
				if id, nearest, ok := matchPilotStop(station, line, pilotStops[code]); ok && nearest {
					names[id] = station.Name
				}
			}
		}
	}
	return names
}

// renameStations 는 이름이 바뀐 역의 stop_name 을 시각표 이름으로 고친다. 괄호 속 노선 표시는 그대로 둔다. 부모역은 이름으로
// 묶이므로, 환승역은 묶음의 모든 승강장이 같은 이름으로 바뀔 때만 고치고 아니면 report.KeptStationNames 에 남긴다.
func renameStations(stops []ktdb.Row, names map[string]string, report *Report) {
	rowByID := map[string]ktdb.Row{}
	for _, stop := range stops {
		rowByID[stop["stop_id"]] = stop
	}
	byBase, order := clusterStations(stops)
	sort.Strings(order)
	for _, base := range order {
		for _, cluster := range byBase[base] {
			renamed, agreed := agreedName(base, cluster.ids, names)
			if renamed == "" {
				continue
			}
			change := base + "→" + renamed
			if !agreed {
				report.KeptStationNames = append(report.KeptStationNames, change)
				continue
			}
			for _, id := range cluster.ids {
				rowByID[id]["stop_name"] = renamed + strings.TrimPrefix(rowByID[id]["stop_name"], base)
			}
			report.RenamedStations = append(report.RenamedStations, change)
		}
	}
}

// agreedName 은 ids 중 시각표 이름이 base 와 다른 것의 새 이름(없으면 "")과, ids 가 모두 그 이름인지를 돌려준다.
func agreedName(base string, ids []string, names map[string]string) (renamed string, agreed bool) {
	agreed = true
	for _, id := range ids {
		name := pilotStationName(names[id])
		if name == "" || comparableName(name) == comparableName(base) {
			agreed = false
			continue
		}
		if renamed != "" && comparableName(name) != comparableName(renamed) {
			agreed = false
		}
		renamed = name
	}
	return renamed, agreed && renamed != ""
}

// pilotStationName 은 시각표 역 이름을 파일럿 표기로 바꾼다. 파일럿은 끝에 "역" 을 붙이지 않으므로("서울역"은 "서울") 그대로
// 두면 같은 역의 다른 노선 승강장과 부모역이 갈린다.
func pilotStationName(name string) string {
	return strings.TrimSuffix(strings.TrimSpace(baseName(name)), "역")
}

// comparableName 은 표기만 다른 이름을 같게 본다: "4·19민주묘지"와 "4.19민주묘지", "서울"과 "서울역".
func comparableName(name string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			return character
		}
		return -1
	}, stationKey(name))
}
