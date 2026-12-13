package build

import (
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
)

// 같은 기준명이 800m 안이면 한 역(신촌 2호선↔경의중앙선 684m), 밖이면 다른 역(가나 1.1km). 부모 좌표는 자식 평균.
// 자식이 둘인 신촌만 승강장 좌표 출입구가 붙는다.
func TestStationGroups(t *testing.T) {
	sinchon2 := ktdb.Row{"stop_id": "RS_1", "stop_name": "신촌(2호선)", "stop_lat": "37.555172", "stop_lon": "126.937004"}
	sinchonKJ := ktdb.Row{"stop_id": "RS_2", "stop_name": "신촌(경의중앙선)", "stop_lat": "37.559776", "stop_lon": "126.942150"}
	gana1 := ktdb.Row{"stop_id": "RS_3", "stop_name": "가나(1호선)", "stop_lat": "37.6791", "stop_lon": "127.0455"}
	gana7 := ktdb.Row{"stop_id": "RS_4", "stop_name": "가나(7호선)", "stop_lat": "37.6891", "stop_lon": "127.0466"}
	t.Run("same_name_within_800m_grouped_beyond_suffixed", func(t *testing.T) {
		out, _ := buildZip(t, inputs{subway: &ktdb.Subway{Stops: []ktdb.Row{sinchon2, sinchonKJ, gana1, gana7}}})
		want := `stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station
RS_1,신촌(2호선),37.555172,126.937004,,ST_신촌
RS_2,신촌(경의중앙선),37.559776,126.942150,,ST_신촌
RS_3,가나(1호선),37.6791,127.0455,,ST_가나
RS_4,가나(7호선),37.6891,127.0466,,ST_가나_2
ST_가나,가나,37.679100,127.045500,1,
ST_가나_2,가나,37.689100,127.046600,1,
ST_신촌,신촌,37.557474,126.939577,1,
EN_RS_1,신촌(2호선),37.555172,126.937004,2,ST_신촌
EN_RS_2,신촌(경의중앙선),37.559776,126.942150,2,ST_신촌
`
		if got := zipText(t, out, "stops.txt"); got != want {
			t.Errorf("stops = %q, want %q", got, want)
		}
	})
	// ktdb.Load 는 맵 순회라 입력 순서가 매번 다르다. 동명이역의 접미사 배정이 순서와 무관해야 한다.
	t.Run("reversed_input_keeps_same_parents", func(t *testing.T) {
		out, _ := buildZip(t, inputs{subway: &ktdb.Subway{Stops: []ktdb.Row{gana7, gana1, sinchonKJ, sinchon2}}})
		want := `stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station
RS_4,가나(7호선),37.6891,127.0466,,ST_가나_2
RS_3,가나(1호선),37.6791,127.0455,,ST_가나
RS_2,신촌(경의중앙선),37.559776,126.942150,,ST_신촌
RS_1,신촌(2호선),37.555172,126.937004,,ST_신촌
ST_가나,가나,37.679100,127.045500,1,
ST_가나_2,가나,37.689100,127.046600,1,
ST_신촌,신촌,37.557474,126.939577,1,
EN_RS_1,신촌(2호선),37.555172,126.937004,2,ST_신촌
EN_RS_2,신촌(경의중앙선),37.559776,126.942150,2,ST_신촌
`
		if got := zipText(t, out, "stops.txt"); got != want {
			t.Errorf("stops = %q, want %q", got, want)
		}
	})
}
