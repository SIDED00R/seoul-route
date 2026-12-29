package ktdb

import "strconv"

// coordinateFix 는 파일럿 stops.txt 의 틀린 승강장 좌표 하나다. 원본 좌표가 from 과 같을 때만 to 로 바꾼다.
type coordinateFix struct {
	stopID   string
	from, to [2]float64 // 위도, 경도
}

var stopCoordinateFixes = []coordinateFix{
	// 도봉과 도봉산(1호선)은 좌표가 서로 바뀌어 있다. 열차 순서(방학→도봉→도봉산→망월사)와 OSM 역 노드가 맞바꾼 쪽과 맞는다.
	{"RS_ACC1_S-1-1902", [2]float64{37.689590, 127.046060}, [2]float64{37.679059, 127.045495}},
	{"RS_ACC1_S-1-1903", [2]float64{37.679059, 127.045495}, [2]float64{37.689590, 127.046060}},
	// 인천공항2터미널(공항철도)은 1터미널 쪽으로 3km 어긋나 있다. 고친 값은 레일포털의 역 좌표이고 OSM 역 노드와도 맞는다.
	{"RS_ACC1_S-1-4215", [2]float64{37.460949, 126.467946}, [2]float64{37.468660, 126.433415}},
}

// fixStopCoordinates 는 stops 행의 좌표를 fixes 대로 고친다. 반환: 그 stop 이 없거나 원본 좌표가 from 과 달라 고치지 않은
// stop_id — 파일럿이 바뀐 것이니 목록을 다시 본다.
func fixStopCoordinates(stops []Row, fixes []coordinateFix) (missed []string) {
	byID := map[string]Row{}
	for _, row := range stops {
		byID[row["stop_id"]] = row
	}
	for _, fix := range fixes {
		row, ok := byID[fix.stopID]
		if !ok {
			missed = append(missed, fix.stopID)
			continue
		}
		latitude, err1 := strconv.ParseFloat(row["stop_lat"], 64)
		longitude, err2 := strconv.ParseFloat(row["stop_lon"], 64)
		if err1 != nil || err2 != nil || latitude != fix.from[0] || longitude != fix.from[1] {
			missed = append(missed, fix.stopID)
			continue
		}
		row["stop_lat"] = strconv.FormatFloat(fix.to[0], 'f', 6, 64)
		row["stop_lon"] = strconv.FormatFloat(fix.to[1], 'f', 6, 64)
	}
	return missed
}
