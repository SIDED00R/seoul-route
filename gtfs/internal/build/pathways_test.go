package build

import (
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

func TestStationPathways(t *testing.T) {
	gangnam2 := ktdb.Row{"stop_id": "RS_1", "stop_name": "강남(2호선)", "stop_lat": "37.4979", "stop_lon": "127.0276"}
	gangnamSB := ktdb.Row{"stop_id": "RS_2", "stop_name": "강남(신분당선)", "stop_lat": "37.4966", "stop_lon": "127.0283"}
	yeoksam := ktdb.Row{"stop_id": "RS_3", "stop_name": "역삼(2호선)", "stop_lat": "37.5006", "stop_lon": "127.0364"}
	seoul1 := ktdb.Row{"stop_id": "RS_4", "stop_name": "서울(1호선)", "stop_lat": "37.5546", "stop_lon": "126.9722"}
	seoul4 := ktdb.Row{"stop_id": "RS_5", "stop_name": "서울(4호선)", "stop_lat": "37.5530", "stop_lon": "126.9720"}
	sinchon2 := ktdb.Row{"stop_id": "RS_1", "stop_name": "신촌(2호선)", "stop_lat": "37.555172", "stop_lon": "126.937004"}
	sinchonKJ := ktdb.Row{"stop_id": "RS_2", "stop_name": "신촌(경의중앙선)", "stop_lat": "37.559776", "stop_lon": "126.942150"}
	// OSM 출입구가 없는 역은 자식 stop 이 2개 이상일 때만 승강장마다 같은 좌표 출입구 + 진입 120/이탈 60 단방향 통로,
	// 승강장 쌍마다 양방향 walkway. 환승 통과시간은 transfers.txt 값이 있으면 그 값(역방향 행이라도), 없으면
	// 거리÷1.0m/s + 60초(서울 직선 178m → 238). 단일 승강장 역(역삼)은 없음.
	t.Run("multi_platform_station_without_osm_entrances_gets_platform_entrances", func(t *testing.T) {
		checkStationPathwaysMultiPlatformGetsPlatformEntrances(t, gangnam2, gangnamSB, yeoksam, seoul1, seoul4)
	})
	// transfers 값이 없고 500m 를 넘는 쌍(신촌 684m)은 통로를 만들지 않는다. 출입구 통로는 그대로.
	t.Run("far_pair_without_transfer_time_gets_no_walkway", func(t *testing.T) {
		checkStationPathwaysFarPairGetsNoWalkway(t, sinchon2, sinchonKJ)
	})
	// OSM 출입구가 어느 승강장 350m 안에 있으면 그 좌표에 출입구를 두고 승강장마다 진입(60+통로 거리)·이탈(30+통로
	// 거리) 통로를 잇는다. 단일 승강장 역도 포함. 출구 번호는 숫자순, 숫자가 아닌 ref 는 OSM name, ref 가 비면 name 을
	// 무시하고 "출입구". 출입구가 없는 다승강장 역(서울)은 승강장 좌표 폴백.
	// 강남 2번 출구 ↔ 강남(2호선): 환승역이라 승강장 좌표 중심, 직선 127m → 통로 거리 (127−120)+82=89 → 진입 149, 이탈 119.
	t.Run("osm_entrances_within_350m_numbered_and_linked", func(t *testing.T) {
		checkStationPathwaysOSMEntrancesNumberedAndLinked(t, gangnam2, gangnamSB, yeoksam, seoul1, seoul4)
	})
	// 신촌: 두 승강장이 684m 떨어져 부모 평균 좌표에서는 실제 출구가 250m 밖이지만 각 승강장에서는 40~55m. 승강장
	// 기준으로 매칭해 붙이고, 출입구↔승강장 통로는 500m 안 승강장에만 잇는다.
	t.Run("entrances_matched_by_platform_linked_to_near_platform_only", func(t *testing.T) {
		checkStationPathwaysEntrancesMatchedByPlatform(t, sinchon2, sinchonKJ)
	})
}

func checkStationPathwaysMultiPlatformGetsPlatformEntrances(
	t *testing.T, gangnam2, gangnamSB, yeoksam, seoul1, seoul4 ktdb.Row) {
	subway := &ktdb.Subway{Stops: []ktdb.Row{gangnamSB, gangnam2, yeoksam, seoul1, seoul4},
		Transfers: []ktdb.Row{{"from_stop_id": "RS_2", "to_stop_id": "RS_1", "transfer_type": "2",
			"min_transfer_time": "178"}}}
	out, _ := buildZip(t, inputs{subway: subway})
	stops := `stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station
RS_2,강남(신분당선),37.4966,127.0283,,ST_강남
RS_1,강남(2호선),37.4979,127.0276,,ST_강남
RS_3,역삼(2호선),37.5006,127.0364,,ST_역삼
RS_4,서울(1호선),37.5546,126.9722,,ST_서울
RS_5,서울(4호선),37.5530,126.9720,,ST_서울
ST_강남,강남,37.497250,127.027950,1,
ST_서울,서울,37.553800,126.972100,1,
ST_역삼,역삼,37.500600,127.036400,1,
EN_RS_1,강남(2호선),37.4979,127.0276,2,ST_강남
EN_RS_2,강남(신분당선),37.4966,127.0283,2,ST_강남
EN_RS_4,서울(1호선),37.5546,126.9722,2,ST_서울
EN_RS_5,서울(4호선),37.5530,126.9720,2,ST_서울
`
	pathways := `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_RS_1,EN_RS_1,RS_1,1,0,120
PWO_RS_1,RS_1,EN_RS_1,1,0,60
PWI_RS_2,EN_RS_2,RS_2,1,0,120
PWO_RS_2,RS_2,EN_RS_2,1,0,60
PW_RS_1_RS_2,RS_1,RS_2,1,1,178
PWI_RS_4,EN_RS_4,RS_4,1,0,120
PWO_RS_4,RS_4,EN_RS_4,1,0,60
PWI_RS_5,EN_RS_5,RS_5,1,0,120
PWO_RS_5,RS_5,EN_RS_5,1,0,60
PW_RS_4_RS_5,RS_4,RS_5,1,1,238
`
	got := []string{zipText(t, out, "stops.txt"), zipText(t, out, "pathways.txt")}
	if want := []string{stops, pathways}; !reflect.DeepEqual(got, want) {
		t.Errorf("stops, pathways = %q, want %q", got, want)
	}
}

func checkStationPathwaysFarPairGetsNoWalkway(t *testing.T, sinchon2, sinchonKJ ktdb.Row) {
	out, _ := buildZip(t, inputs{subway: &ktdb.Subway{Stops: []ktdb.Row{sinchon2, sinchonKJ}}})
	want := `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_RS_1,EN_RS_1,RS_1,1,0,120
PWO_RS_1,RS_1,EN_RS_1,1,0,60
PWI_RS_2,EN_RS_2,RS_2,1,0,120
PWO_RS_2,RS_2,EN_RS_2,1,0,60
`
	if got := zipText(t, out, "pathways.txt"); got != want {
		t.Errorf("pathways = %q, want %q", got, want)
	}
}

func newStationPathwaysOSMEntrances() []osm.Entrance {
	return []osm.Entrance{
		{Latitude: 37.4980, Longitude: 127.0290, Reference: "10"},                       // 가장 가까운 승강장 강남(2호선)에서 124m
		{Latitude: 37.4968, Longitude: 127.0272, Reference: "2"},                        // 강남(신분당선)에서 100m
		{Latitude: 37.4940, Longitude: 127.0240, Reference: "9"},                        // 가장 가까운 승강장까지 477m → 무시
		{Latitude: 37.4939, Longitude: 127.0283, Reference: "11"},                       // 강남(신분당선)에서 300m → 매칭
		{Latitude: 37.4930, Longitude: 127.0283, Reference: "12"},                       // 400m → 무시(350m 밖)
		{Latitude: 37.5008, Longitude: 127.0370, Reference: ""},                         // 역삼 57m, 번호 없음
		{Latitude: 37.5004, Longitude: 127.0360, Reference: "엘리베이터", Name: "역삼(엘리베이터)"}, // 숫자가 아닌 ref → name
		{Latitude: 37.5010, Longitude: 127.0368, Reference: "", Name: "3"},              // ref 없음 → name 을 보지 않는다
	}
}

const stationPathwaysOSMStops = `stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station
RS_1,강남(2호선),37.4979,127.0276,,ST_강남
RS_2,강남(신분당선),37.4966,127.0283,,ST_강남
RS_3,역삼(2호선),37.5006,127.0364,,ST_역삼
RS_4,서울(1호선),37.5546,126.9722,,ST_서울
RS_5,서울(4호선),37.5530,126.9720,,ST_서울
ST_강남,강남,37.497250,127.027950,1,
ST_서울,서울,37.553800,126.972100,1,
ST_역삼,역삼,37.500600,127.036400,1,
EN_ST_강남_1,강남 2번 출구,37.496800,127.027200,2,ST_강남
EN_ST_강남_2,강남 10번 출구,37.498000,127.029000,2,ST_강남
EN_ST_강남_3,강남 11번 출구,37.493900,127.028300,2,ST_강남
EN_RS_4,서울(1호선),37.5546,126.9722,2,ST_서울
EN_RS_5,서울(4호선),37.5530,126.9720,2,ST_서울
EN_ST_역삼_1,역삼 출입구,37.500800,127.037000,2,ST_역삼
EN_ST_역삼_2,역삼 출입구,37.501000,127.036800,2,ST_역삼
EN_ST_역삼_3,역삼(엘리베이터),37.500400,127.036000,2,ST_역삼
`

const stationPathwaysOSMPathways = `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_EN_ST_강남_1_RS_1,EN_ST_강남_1,RS_1,1,0,149
PWO_EN_ST_강남_1_RS_1,RS_1,EN_ST_강남_1,1,0,119
PWI_EN_ST_강남_1_RS_2,EN_ST_강남_1,RS_2,1,0,142
PWO_EN_ST_강남_1_RS_2,RS_2,EN_ST_강남_1,1,0,112
PWI_EN_ST_강남_2_RS_1,EN_ST_강남_2,RS_1,1,0,146
PWO_EN_ST_강남_2_RS_1,RS_1,EN_ST_강남_2,1,0,116
PWI_EN_ST_강남_2_RS_2,EN_ST_강남_2,RS_2,1,0,189
PWO_EN_ST_강남_2_RS_2,RS_2,EN_ST_강남_2,1,0,159
PWI_EN_ST_강남_3_RS_1,EN_ST_강남_3,RS_1,1,0,471
PWO_EN_ST_강남_3_RS_1,RS_1,EN_ST_강남_3,1,0,441
PWI_EN_ST_강남_3_RS_2,EN_ST_강남_3,RS_2,1,0,322
PWO_EN_ST_강남_3_RS_2,RS_2,EN_ST_강남_3,1,0,292
PW_RS_1_RS_2,RS_1,RS_2,1,1,217
PWI_RS_4,EN_RS_4,RS_4,1,0,120
PWO_RS_4,RS_4,EN_RS_4,1,0,60
PWI_RS_5,EN_RS_5,RS_5,1,0,120
PWO_RS_5,RS_5,EN_RS_5,1,0,60
PW_RS_4_RS_5,RS_4,RS_5,1,1,238
PWI_EN_ST_역삼_1_RS_3,EN_ST_역삼_1,RS_3,1,0,142
PWO_EN_ST_역삼_1_RS_3,RS_3,EN_ST_역삼_1,1,0,112
PWI_EN_ST_역삼_2_RS_3,EN_ST_역삼_2,RS_3,1,0,142
PWO_EN_ST_역삼_2_RS_3,RS_3,EN_ST_역삼_2,1,0,112
PWI_EN_ST_역삼_3_RS_3,EN_ST_역삼_3,RS_3,1,0,142
PWO_EN_ST_역삼_3_RS_3,RS_3,EN_ST_역삼_3,1,0,112
`

func checkStationPathwaysOSMEntrancesNumberedAndLinked(
	t *testing.T, gangnam2, gangnamSB, yeoksam, seoul1, seoul4 ktdb.Row) {
	entrances := newStationPathwaysOSMEntrances()
	subway := &ktdb.Subway{Stops: []ktdb.Row{gangnam2, gangnamSB, yeoksam, seoul1, seoul4}}
	out, _ := buildZip(t, inputs{subway: subway, entrances: entrances})
	got := []string{zipText(t, out, "stops.txt"), zipText(t, out, "pathways.txt")}
	if want := []string{stationPathwaysOSMStops, stationPathwaysOSMPathways}; !reflect.DeepEqual(got, want) {
		t.Errorf("stops, pathways = %q, want %q", got, want)
	}
}

func checkStationPathwaysEntrancesMatchedByPlatform(t *testing.T, sinchon2, sinchonKJ ktdb.Row) {
	entrances := []osm.Entrance{
		{Latitude: 37.555500, Longitude: 126.936800, Reference: "3"}, // 2호선 승강장 40m
		{Latitude: 37.559300, Longitude: 126.942300, Reference: "1"}, // 경의중앙선 승강장 55m
	}
	out, _ := buildZip(t, inputs{subway: &ktdb.Subway{Stops: []ktdb.Row{sinchon2, sinchonKJ}}, entrances: entrances})
	want := `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_EN_ST_신촌_1_RS_2,EN_ST_신촌_1,RS_2,1,0,142
PWO_EN_ST_신촌_1_RS_2,RS_2,EN_ST_신촌_1,1,0,112
PWI_EN_ST_신촌_2_RS_1,EN_ST_신촌_2,RS_1,1,0,142
PWO_EN_ST_신촌_2_RS_1,RS_1,EN_ST_신촌_2,1,0,112
`
	if got := zipText(t, out, "pathways.txt"); got != want {
		t.Errorf("pathways = %q, want %q", got, want)
	}
}
