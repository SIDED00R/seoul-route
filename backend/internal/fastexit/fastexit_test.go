package fastexit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// apiRow 는 빠른하차 파일의 한 행이다.
type apiRow struct {
	Line           string `json:"lineNm"`
	Station        string `json:"stnNm"`
	Side           string `json:"upbdnbSe"`
	Toward         string `json:"drtnInfo"`
	Door           string `json:"qckgffVhclDoorNo"`
	Facility       string `json:"plfmCmgFac"`
	ElevatorNumber string `json:"elvtrNo"`
	FacPstn        string `json:"facPstnNm"`
}

// apiEscalator 는 에스컬레이터 파일의 한 행이다.
type apiEscalator struct {
	No        string `json:"ESCAL_NO"`
	Direction string `json:"DIRECTION"`
	Position  string `json:"INSTL_PSTN"`
}

// loadIndex 는 두 행 목록을 파일로 저장하고 Load 로 읽는다.
func loadIndex(t *testing.T, rows []apiRow, escalators []apiEscalator) *Index {
	t.Helper()
	directory := t.TempDir()
	path, escalatorPath := filepath.Join(directory, "f.json"), filepath.Join(directory, "e.json")
	writeRows(t, path, rows)
	writeRows(t, escalatorPath, escalators)
	index, err := Load(path, escalatorPath)
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func writeRows(t *testing.T, path string, rows any) {
	t.Helper()
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// 에스컬레이터 행에는 승강기번호를 붙인다 — 그 번호로 운행방향을 찾는다.
func row(line, station, side, toward, door, fac string) apiRow {
	row := apiRow{Line: line, Station: station, Side: side, Toward: toward, Door: door, Facility: fac}
	if fac == "에스컬레이터" {
		row.ElevatorNumber = "UP-" + station + door // sample() 의 방향표에서 전부 상행으로 둔다
	}
	return row
}

// upEscalators 는 sample() 의 에스컬레이터를 전부 상행으로 두는 방향표.
func upEscalators(rows []apiRow) []apiEscalator {
	var out []apiEscalator
	for _, row := range rows {
		if row.ElevatorNumber != "" {
			out = append(out, apiEscalator{No: row.ElevatorNumber, Direction: "상행", Position: "1번 출입구"})
		}
	}
	return out
}

// 사당 2호선: 상행은 방배 방면, 하행은 낙성대 방면.
func sample(t *testing.T) *Index {
	t.Helper()
	rows := []apiRow{
		row("2호선", "사당", "상행", "방배", "8-1", "계단"),
		row("2호선", "사당", "상행", "방배", "3-3", "계단"),
		row("2호선", "사당", "상행", "방배", "3-3", "에스컬레이터"),
		row("2호선", "사당", "상행", "방배", "3-3", "에스컬레이터"), // 같은 칸의 설비가 둘이면 행도 둘이다
		row("2호선", "사당", "상행", "방배", "10-4", "엘리베이터"),
		row("2호선", "사당", "상행", "방배", "NA-NA", "엘리베이터"),
		row("2호선", "사당", "하행", "낙성대", "5-2", "계단"),
		row("4호선", "사당", "상행", "총신대입구(이수)", "1-1", "계단"),
		row("1호선", "서울역", "하행", "남영", "2-3", "에스컬레이터"),
		row("1호선", "서울역", "상행", "시청", "9-3", "에스컬레이터"),
		row("7호선", "건대입구", "상행", "자양", "4-2", "계단"),
		row("7호선", "건대입구", "하행", "어린이대공원", "6-1", "계단"),
		row("3호선", "종로3가", "상행", "안국", "3-2,3-3 사이", "엘리베이터"),
		row("3호선", "종로3가", "상행", "안국", "1-1", "엘리베이터"),
		row("3호선", "종로3가", "하행", "을지로3가", "7-1", "엘리베이터"),
		row("3호선", "충무로", "상행", "을지로3가", "10-2", "계단"),
		row("3호선", "충무로", "상행", "을지로3가", "3-2,3-3 사이", "계단"),
		row("3호선", "충무로", "하행", "동대입구", "5-2", "계단"),
	}
	return loadIndex(t, rows, upEscalators(rows))
}

func TestIndexLookup(t *testing.T) {
	index := sample(t)

	t.Run("prev_stop_on_down_side_returns_up_side_facilities_in_order", func(t *testing.T) {
		checkIndexLookupPreviousStopOnDownSideReturnsUpSideFacilitiesInOrder(t, index)
	})
	t.Run("prev_stop_on_up_side_returns_down_side_facilities", func(t *testing.T) {
		checkIndexLookupPreviousStopOnUpSideReturnsDownSideFacilities(t, index)
	})
	t.Run("between_doors_notation_sorted_by_first_door", func(t *testing.T) {
		checkIndexLookupBetweenDoorsNotationSortedByFirstDoor(t, index)
	})
	t.Run("station_suffix_yeok_matches_gtfs_name", func(t *testing.T) {
		checkIndexLookupStationSuffixYeokMatchesGTFSName(t, index)
	})
	t.Run("renamed_station_matches_old_gtfs_name", func(t *testing.T) {
		checkIndexLookupRenamedStationMatchesOldGTFSName(t, index)
	})
	t.Run("prev_stop_matching_no_direction_returns_nil", func(t *testing.T) {
		checkIndexLookupPreviousStopMatchingNoDirectionReturnsNil(t, index)
	})
	t.Run("empty_prev_stop_returns_nil", checkIndexLookupEmptyPreviousStopReturnsNil)
	t.Run("down_and_unknown_escalators_dropped", checkIndexLookupDownAndUnknownEscalatorsDropped)
	t.Run("transfer_passage_facilities_grouped_separately", checkIndexLookupTransferPassageFacilitiesGroupedSeparately)
}

// 낙성대를 지나 사당에 내리면 방배 방면(상행) 승강장이다. 설비 순서는 에스컬레이터·계단, 칸은 앞에서부터.
func checkIndexLookupPreviousStopOnDownSideReturnsUpSideFacilitiesInOrder(t *testing.T, index *Index) {
	want := []Facility{{"에스컬레이터", []string{"3-3"}}, {"계단", []string{"3-3", "8-1"}}} // 엘리베이터는 안 싣는다
	if got := index.Lookup("2호선", "사당(2호선)", "낙성대"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func checkIndexLookupPreviousStopOnUpSideReturnsDownSideFacilities(t *testing.T, index *Index) {
	want := []Facility{{"계단", []string{"5-2"}}}
	if got := index.Lookup("2호선", "사당", "방배"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 두 문 사이 표기는 그대로 싣고 첫 칸-문으로 줄 세운다.
func checkIndexLookupBetweenDoorsNotationSortedByFirstDoor(t *testing.T, index *Index) {
	want := []Facility{{"계단", []string{"3-2,3-3 사이", "10-2"}}}
	if got := index.Lookup("3호선", "충무로", "동대입구"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// API 는 "서울역", GTFS 는 "서울(1호선)".
func checkIndexLookupStationSuffixYeokMatchesGTFSName(t *testing.T, index *Index) {
	want := []Facility{{"에스컬레이터", []string{"2-3"}}}
	if got := index.Lookup("1호선", "서울(1호선)", "시청(1호선)"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// API 는 새 이름 "자양", GTFS 는 옛 이름 "뚝섬유원지".
func checkIndexLookupRenamedStationMatchesOldGTFSName(t *testing.T, index *Index) {
	want := []Facility{{"계단", []string{"6-1"}}}
	if got := index.Lookup("7호선", "건대입구(7호선)", "뚝섬유원지"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func checkIndexLookupPreviousStopMatchingNoDirectionReturnsNil(t *testing.T, index *Index) {
	if got := index.Lookup("2호선", "사당", "교대"); got != nil {
		t.Errorf("got %+v, want nil", got)
	}
}

// 방면이 비어 있는 행이 있어도 직전 정차역을 모르면 방향을 정하지 않는다.
func checkIndexLookupEmptyPreviousStopReturnsNil(t *testing.T) {
	blankToward := loadIndex(t, []apiRow{
		{Line: "2호선", Station: "사당", Side: "상행", Toward: "", Door: "3-3", Facility: "계단"},
		{Line: "2호선", Station: "사당", Side: "하행", Toward: "낙성대", Door: "5-2", Facility: "계단"},
	}, nil)
	if got := blankToward.Lookup("2호선", "사당", ""); got != nil {
		t.Errorf("got %+v, want nil", got)
	}
}

// 에스컬레이터는 올라가는 것만 싣는다. 방향을 모르면 싣지 않는다.
func checkIndexLookupDownAndUnknownEscalatorsDropped(t *testing.T) {
	rows := []apiRow{
		{Line: "4호선", Station: "사당", Side: "하행", Toward: "남태령", Door: "1-1", Facility: "에스컬레이터",
			ElevatorNumber: "DOWN"},
		{Line: "4호선", Station: "사당", Side: "하행", Toward: "남태령", Door: "3-3", Facility: "에스컬레이터",
			ElevatorNumber: "UP"},
		{Line: "4호선", Station: "사당", Side: "하행", Toward: "남태령", Door: "7-2", Facility: "에스컬레이터",
			ElevatorNumber: "없는번호"},
		{Line: "4호선", Station: "사당", Side: "하행", Toward: "남태령", Door: "5-2", Facility: "계단"},
		{Line: "4호선", Station: "사당", Side: "상행", Toward: "총신대입구", Door: "9-1", Facility: "계단"},
	}
	escalators := loadIndex(t, rows, []apiEscalator{
		{No: "DOWN", Direction: "하행", Position: "1번 출입구"},
		{No: "UP", Direction: "상행", Position: "2번 출입구"},
	})
	want := []Facility{{"에스컬레이터", []string{"3-3"}}, {"계단", []string{"5-2"}}}
	if got := escalators.Lookup("4호선", "사당(4호선)", "총신대입구"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 환승 통로로 이어지는 설비는 따로 묶는다. 설치위치(에스컬레이터)나 설비 위치 설명(계단)에서 알아낸다.
func checkIndexLookupTransferPassageFacilitiesGroupedSeparately(t *testing.T) {
	rows := []apiRow{
		{Line: "3호선", Station: "종로3가", Side: "하행", Toward: "을지로3가", Door: "1-1", Facility: "에스컬레이터",
			ElevatorNumber: "T"},
		{Line: "3호선", Station: "종로3가", Side: "하행", Toward: "을지로3가", Door: "4-2", Facility: "에스컬레이터",
			ElevatorNumber: "P"},
		{Line: "3호선", Station: "종로3가", Side: "하행", Toward: "을지로3가", Door: "8-4", Facility: "계단",
			FacPstn: "환승통로(을지로3가 방면8-4)"},
		{Line: "3호선", Station: "종로3가", Side: "상행", Toward: "안국", Door: "2-2", Facility: "계단"},
	}
	transfers := loadIndex(t, rows, []apiEscalator{
		{No: "T", Direction: "상행", Position: "환승통로(1,5호선)"},
		{No: "P", Direction: "상행", Position: "3번 출입구"},
	})
	want := []Facility{{"에스컬레이터", []string{"4-2"}}, {"환승통로 에스컬레이터", []string{"1-1"}},
		{"환승통로 계단", []string{"8-4"}}}
	if got := transfers.Lookup("3호선", "종로3가", "안국"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoad(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "f.json")
	if err := os.WriteFile(path, []byte(`[{"lineNm":"2호선","stnNm":"사당","upbdnbSe":"상행","drtnInfo":"방배",`+
		`"qckgffVhclDoorNo":"3-3","plfmCmgFac":"계단","crtrYmd":"20241231"},`+
		`{"lineNm":"2호선","stnNm":"사당","upbdnbSe":"상행","drtnInfo":"방배","qckgffVhclDoorNo":"3-3",`+
		`"plfmCmgFac":"에스컬레이터","elvtrNo":"1806-600"},`+
		`{"lineNm":"2호선","stnNm":"사당","upbdnbSe":"하행","drtnInfo":"낙성대","qckgffVhclDoorNo":"5-2","plfmCmgFac":"계단"}]`),
		0o644); err != nil {
		t.Fatal(err)
	}
	escalatorPath := filepath.Join(directory, "e.json")
	if err := os.WriteFile(escalatorPath, []byte(`[{"ESCAL_NO":"1806-600","DIRECTION":"상행","SECTION":"B2-B1",`+
		`"INSTL_PSTN":"1번 출입구"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("api_rows_and_escalator_directions_read", func(t *testing.T) {
		index, err := Load(path, escalatorPath)
		if err != nil {
			t.Fatal(err)
		}
		want := []Facility{{"에스컬레이터", []string{"3-3"}}, {"계단", []string{"3-3"}}}
		if got := index.Lookup("2호선", "사당", "낙성대"); !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})
	t.Run("missing_escalator_file_keeps_stairs_only", func(t *testing.T) {
		index, err := Load(path, filepath.Join(directory, "none.json"))
		if err != nil {
			t.Fatal(err)
		}
		want := []Facility{{"계단", []string{"3-3"}}}
		if got := index.Lookup("2호선", "사당", "낙성대"); !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})
}
