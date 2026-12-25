package fastexit

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
)

// loadTransferSample 은 1호선 다 역에서 2호선으로 갈아타는 자료다. 1호선은 가-나-다-라 이고 급행은 가-다-라 만 선다.
func loadTransferSample(t *testing.T) *TransferIndex {
	t.Helper()
	directory := t.TempDir()
	patternsPath, path := filepath.Join(directory, "patterns.json"), filepath.Join(directory, "transfer.json")
	writeRows(t, patternsPath, map[string]any{"patterns": []map[string]any{
		{"line": "1호선", "stations": []string{"가", "나", "다", "라"}},
		{"line": "1호선", "stations": []string{"라", "다", "나", "가"}},
		{"line": "2호선", "stations": []string{"북", "다", "남"}},
		{"line": "2호선", "stations": []string{"남", "다", "북"}},
	}})
	writeRows(t, path, []map[string]string{
		{"line": "1호선", "station": "다", "previous": "나", "transfer_line": "2호선", "next": "북", "door": "1-1"},
		{"line": "1호선", "station": "다", "previous": "나", "transfer_line": "2호선", "next": "남", "door": "9-4"},
		{"line": "1호선", "station": "다", "previous": "라", "transfer_line": "2호선", "next": "북", "door": "5-2"},
		{"line": "1호선", "station": "다", "previous": "나", "transfer_line": "9호선", "next": "", "door": "3-3"},
	})
	patterns, err := railpattern.Load(patternsPath)
	if err != nil {
		t.Fatal(err)
	}
	index, err := LoadTransfers(path, patterns)
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func TestTransferIndexApply(t *testing.T) {
	index := loadTransferSample(t)
	facilities := []Facility{{Name: "계단", Doors: []string{"2-2"}}, {Name: "환승통로 계단", Doors: []string{"7-7"}}}
	withDoors := func(doors ...string) []Facility {
		return []Facility{facilities[0], {Name: "환승통로", Doors: doors}}
	}
	cases := []struct {
		name     string
		transfer Transfer
		want     []Facility
	}{
		{"express_previous_stop_uses_row_of_same_direction",
			Transfer{Line: "1호선", Station: "다(1호선)", Previous: "가", ToLine: "2호선", Next: "남"}, withDoors("9-4")},
		{"opposite_direction_uses_its_own_row",
			Transfer{Line: "1호선", Station: "다", Previous: "라", ToLine: "2호선", Next: "북"}, withDoors("5-2")},
		{"row_without_next_station_used_for_any_direction",
			Transfer{Line: "1호선", Station: "다", Previous: "나", ToLine: "9호선", Next: "동"}, withDoors("3-3")},
		{"line_without_rows_keeps_facilities",
			Transfer{Line: "1호선", Station: "다", Previous: "나", ToLine: "3호선", Next: "북"}, facilities},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := index.Apply(facilities, tc.transfer); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Apply = %+v, want %+v", got, tc.want)
			}
		})
	}
}
