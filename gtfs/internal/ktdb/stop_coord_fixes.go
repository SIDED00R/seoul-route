package ktdb

import "strconv"

// coordFix 는 파일럿 stops.txt 의 틀린 승강장 좌표 하나다. 원본 좌표가 from 과 같을 때만 to 로 바꾼다.
type coordFix struct {
	stopID   string
	from, to [2]float64 // 위도, 경도
}

// stopCoordFixes: 1호선 도봉·도봉산(1호선) 좌표가 서로 바뀌어 있다. 열차 순서는 방학→도봉→도봉산→망월사인데 파일럿
// 위도는 도봉 37.689590, 도봉산 37.679059 이고, OSM 역 노드는 도봉 37.679208, 도봉산 37.689188 이다(2026-11-29,
// 이슈 #191). 두 값을 맞바꾼다.
var stopCoordFixes = []coordFix{
	{"RS_ACC1_S-1-1902", [2]float64{37.689590, 127.046060}, [2]float64{37.679059, 127.045495}}, // 도봉
	{"RS_ACC1_S-1-1903", [2]float64{37.679059, 127.045495}, [2]float64{37.689590, 127.046060}}, // 도봉산(1호선)
}

// fixStopCoords 는 stops 행의 좌표를 fixes 대로 고친다. 반환: 그 stop 이 없거나 원본 좌표가 from 과 달라 고치지 않은
// stop_id — 파일럿이 바뀐 것이니 목록을 다시 본다.
func fixStopCoords(stops []Row, fixes []coordFix) (missed []string) {
	byID := map[string]Row{}
	for _, r := range stops {
		byID[r["stop_id"]] = r
	}
	for _, f := range fixes {
		r, ok := byID[f.stopID]
		if !ok {
			missed = append(missed, f.stopID)
			continue
		}
		lat, e1 := strconv.ParseFloat(r["stop_lat"], 64)
		lon, e2 := strconv.ParseFloat(r["stop_lon"], 64)
		if e1 != nil || e2 != nil || lat != f.from[0] || lon != f.from[1] {
			missed = append(missed, f.stopID)
			continue
		}
		r["stop_lat"] = strconv.FormatFloat(f.to[0], 'f', 6, 64)
		r["stop_lon"] = strconv.FormatFloat(f.to[1], 'f', 6, 64)
	}
	return missed
}
