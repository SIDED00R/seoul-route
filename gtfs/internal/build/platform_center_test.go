package build

import (
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
)

// 합성 좌표. 승강장 좌표가 승강장 남쪽 끝이고 같은 이름 OSM 역 노드가 승강장 가운데(북쪽 99m)에 있으면 그 노드에서 통로
// 거리를 잰다. 통로 거리는 중심에서 120m 안이면 평균 걷기 82m, 밖이면 (직선−120)+82. 진입 60·이탈 30초를 더한다.
func TestPlatformCenters(t *testing.T) {
	gana := ktdb.Row{"stop_id": "RS_1", "stop_name": "가나(4호선)", "stop_lat": "37.500000", "stop_lon": "127.000000"}
	entrances := []osm.Entrance{
		{Latitude: 37.4996, Longitude: 127.0, Reference: "1"},   // 좌표에서 남쪽 44m, 노드에서 143m
		{Latitude: 37.501817, Longitude: 127.0, Reference: "2"}, // 좌표에서 북쪽 202m, 노드에서 103m
		{Latitude: 37.501619, Longitude: 127.0, Reference: "3"}, // 좌표에서 북쪽 180m, 노드에서 81m
	}
	for _, testCase := range newPlatformCenterCases() {
		t.Run(testCase.name, func(t *testing.T) {
			checkPlatformCentersCase(t, gana, entrances, testCase)
		})
	}
	// 승강장이 둘인 역(환승역)은 같은 이름 노드가 있어도 승강장 좌표에서 잰다 — 노드가 다른 노선 승강장 쪽일 수 있다.
	t.Run("transfer_station_measured_from_platform", func(t *testing.T) {
		checkPlatformCentersTransferStationMeasuredFromPlatform(t, gana, entrances)
	})
}

// 1번: (143−120)+82=105 → 진입 165·이탈 135. 2번·3번: 120m 안이라 82 → 142·112.
const platformCenterFromNode = `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_EN_ST_가나_1_RS_1,EN_ST_가나_1,RS_1,1,0,165
PWO_EN_ST_가나_1_RS_1,RS_1,EN_ST_가나_1,1,0,135
PWI_EN_ST_가나_2_RS_1,EN_ST_가나_2,RS_1,1,0,142
PWO_EN_ST_가나_2_RS_1,RS_1,EN_ST_가나_2,1,0,112
PWI_EN_ST_가나_3_RS_1,EN_ST_가나_3,RS_1,1,0,142
PWO_EN_ST_가나_3_RS_1,RS_1,EN_ST_가나_3,1,0,112
`

// 1번 82 → 142·112, 2번 (202−120)+82=164 → 224·194, 3번 (180−120)+82=142 → 202·172.
const platformCenterFromPlatform = `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_EN_ST_가나_1_RS_1,EN_ST_가나_1,RS_1,1,0,142
PWO_EN_ST_가나_1_RS_1,RS_1,EN_ST_가나_1,1,0,112
PWI_EN_ST_가나_2_RS_1,EN_ST_가나_2,RS_1,1,0,224
PWO_EN_ST_가나_2_RS_1,RS_1,EN_ST_가나_2,1,0,194
PWI_EN_ST_가나_3_RS_1,EN_ST_가나_3,RS_1,1,0,202
PWO_EN_ST_가나_3_RS_1,RS_1,EN_ST_가나_3,1,0,172
`

type platformCenterCase struct {
	name     string
	stations []osm.Station
	want     string
}

func newPlatformCenterCases() []platformCenterCase {
	node := osm.Station{Latitude: 37.500890, Longitude: 127.0, Name: "가나역"}   // 이름 끝 "역"은 비교에서 뺀다
	farther := osm.Station{Latitude: 37.501349, Longitude: 127.0, Name: "가나"} // 북쪽 150m, 출입구 평균 92m
	return []platformCenterCase{
		{"nearest_same_name_node_first_measured_from_node", []osm.Station{node, farther}, platformCenterFromNode},
		{"nearest_same_name_node_last_measured_from_node", []osm.Station{farther, node}, platformCenterFromNode},
		// 150m 노드에서 1번 194m → (194−120)+82=156 → 216·186.
		{
			"parenthesized_name_node_measured_from_node",
			[]osm.Station{{Latitude: 37.501349, Longitude: 127.0, Name: "가나 (4호선)"}},
			`pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_EN_ST_가나_1_RS_1,EN_ST_가나_1,RS_1,1,0,216
PWO_EN_ST_가나_1_RS_1,RS_1,EN_ST_가나_1,1,0,186
PWI_EN_ST_가나_2_RS_1,EN_ST_가나_2,RS_1,1,0,142
PWO_EN_ST_가나_2_RS_1,RS_1,EN_ST_가나_2,1,0,112
PWI_EN_ST_가나_3_RS_1,EN_ST_가나_3,RS_1,1,0,142
PWO_EN_ST_가나_3_RS_1,RS_1,EN_ST_가나_3,1,0,112
`,
		},
		{"no_node_measured_from_platform", nil, platformCenterFromPlatform},
		{
			"other_name_node_measured_from_platform",
			[]osm.Station{{Latitude: 37.500890, Longitude: 127.0, Name: "다라"}},
			platformCenterFromPlatform,
		},
		{
			"node_beyond_200m_measured_from_platform",
			[]osm.Station{{Latitude: 37.502, Longitude: 127.0, Name: "가나"}},
			platformCenterFromPlatform,
		},
		// 남쪽 167m 노드는 출입구 평균 279m 로 좌표(142m)보다 멀다.
		{
			"node_farther_from_entrances_measured_from_platform",
			[]osm.Station{{Latitude: 37.4985, Longitude: 127.0, Name: "가나"}},
			platformCenterFromPlatform,
		},
	}
}

func checkPlatformCentersCase(t *testing.T, gana ktdb.Row, entrances []osm.Entrance, testCase platformCenterCase) {
	out, _ := buildZip(t,
		inputs{subway: &ktdb.Subway{Stops: []ktdb.Row{gana}}, entrances: entrances, stations: testCase.stations})
	if got := zipText(t, out, "pathways.txt"); got != testCase.want {
		t.Errorf("pathways = %q, want %q", got, testCase.want)
	}
}

func checkPlatformCentersTransferStationMeasuredFromPlatform(t *testing.T, gana ktdb.Row, entrances []osm.Entrance) {
	subway := &ktdb.Subway{Stops: []ktdb.Row{gana,
		{"stop_id": "RS_2", "stop_name": "가나(7호선)", "stop_lat": "37.500000", "stop_lon": "127.002000"}}}
	out, _ := buildZip(t, inputs{subway: subway, entrances: entrances[1:2],
		stations: []osm.Station{{Latitude: 37.500890, Longitude: 127.0, Name: "가나"}}})
	want := `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_EN_ST_가나_1_RS_1,EN_ST_가나_1,RS_1,1,0,224
PWO_EN_ST_가나_1_RS_1,RS_1,EN_ST_가나_1,1,0,194
PWI_EN_ST_가나_1_RS_2,EN_ST_가나_1,RS_2,1,0,290
PWO_EN_ST_가나_1_RS_2,RS_2,EN_ST_가나_1,1,0,260
PW_RS_1_RS_2,RS_1,RS_2,1,1,236
`
	if got := zipText(t, out, "pathways.txt"); got != want {
		t.Errorf("pathways = %q, want %q", got, want)
	}
}

// 경전철 노선 trip 이 서는 승강장은 반길이 40m·평균 걷기 34m 로 잰다. 승강장 좌표에서 60m 출구: (60−40)+34=54 →
// 진입 114·이탈 84(중전철이면 82 → 142·112).
func TestEntranceWalkMeters(t *testing.T) {
	t.Run("light_rail_platform_uses_shorter_platform", func(t *testing.T) {
		subway := &ktdb.Subway{
			Routes:    []ktdb.Row{{"route_id": "R1", "route_short_name": "우이신설경전철", "route_long_name": "우이신설경전철"}},
			Trips:     []ktdb.Row{{"route_id": "R1", "trip_id": "T1"}},
			StopTimes: []ktdb.Row{pilotStopTime("T1", "05:00:00", "RS_1", "1"), pilotStopTime("T1", "05:02:00", "RS_3", "2")},
			Stops: []ktdb.Row{
				{"stop_id": "RS_1", "stop_name": "가나", "stop_lat": "37.500000", "stop_lon": "127.000000"},
				{"stop_id": "RS_3", "stop_name": "다라", "stop_lat": "37.510000", "stop_lon": "127.000000"},
			},
		}
		out, _ := buildZip(t,
			inputs{subway: subway, entrances: []osm.Entrance{{Latitude: 37.50054, Longitude: 127.0, Reference: "1"}}})
		want := `pathway_id,from_stop_id,to_stop_id,pathway_mode,is_bidirectional,traversal_time
PWI_EN_ST_가나_1_RS_1,EN_ST_가나_1,RS_1,1,0,114
PWO_EN_ST_가나_1_RS_1,RS_1,EN_ST_가나_1,1,0,84
`
		if got := zipText(t, out, "pathways.txt"); got != want {
			t.Errorf("pathways = %q, want %q", got, want)
		}
	})
}
