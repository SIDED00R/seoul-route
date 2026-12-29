package fastexit

import (
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
)

// transferFacility 는 갈아탈 승강장으로 가는 통로의 이름이다. 앱은 갈아탈 때 이 말로 시작하는 설비를 먼저 고른다.
const transferFacility = "환승통로"

// transferDoorsMax 는 갈아탄 열차의 방면을 자료에서 찾지 못했을 때 함께 싣는 칸-문 수의 상한이다. 더 많으면 고를 수 없다.
const transferDoorsMax = 2

// transferRow 는 otp/rail/fetch_fast_transfers.py 가 저장한 한 행이다. Next 가 비어 있으면 갈아탄 열차의 방면을 가리지
// 않는다.
type transferRow struct {
	Line         string `json:"line"`
	Station      string `json:"station"`
	Previous     string `json:"previous"`
	TransferLine string `json:"transfer_line"`
	Next         string `json:"next"`
	Door         string `json:"door"`
}

// Transfer 는 갈아타기 한 번이다. Previous 는 내리는 열차의 직전 역, Next 는 갈아탄 열차의 다음 역이다.
type Transfer struct {
	Line, Station, Previous, ToLine, Next string
}

// TransferIndex 는 (내리는 노선, 역) → 빠른 환승 행이다. patterns 로 급행과 완행의 이웃 역이 같은 방면인지 가린다.
type TransferIndex struct {
	rows     map[[2]string][]transferRow
	patterns *railpattern.Index
}

// LoadTransfers 는 otp/rail/fetch_fast_transfers.py 가 저장한 JSON 을 읽는다.
func LoadTransfers(path string, patterns *railpattern.Index) (*TransferIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []transferRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	index := &TransferIndex{rows: map[[2]string][]transferRow{}, patterns: patterns}
	for _, row := range rows {
		pair := [2]string{row.Line, row.Station}
		index.rows[pair] = append(index.rows[pair], row)
	}
	return index, nil
}

// Len 은 자료가 있는 (노선, 역) 수.
func (ix *TransferIndex) Len() int { return len(ix.rows) }

// Apply 는 하차역 설비 목록의 환승통로를 transfer 에 맞는 칸-문으로 바꾼다. 원래 목록의 환승통로는 어느 노선으로 가는
// 통로인지 가리지 않는다. 자료가 없으면 목록을 그대로 돌려준다.
func (ix *TransferIndex) Apply(facilities []Facility, transfer Transfer) []Facility {
	doors := ix.findDoors(transfer)
	if len(doors) == 0 {
		return facilities
	}
	kept := slices.DeleteFunc(slices.Clone(facilities), func(facility Facility) bool {
		return strings.HasPrefix(facility.Name, transferFacility)
	})
	return append(kept, Facility{Name: transferFacility, Doors: doors})
}

func (ix *TransferIndex) findDoors(transfer Transfer) []string {
	station := railpattern.NormalizeStation(transfer.Station)
	var exact, all []string
	for _, row := range ix.rows[[2]string{transfer.Line, station}] {
		if row.TransferLine != transfer.ToLine ||
			!ix.patterns.SameDirection(row.Line, station, row.Previous, transfer.Previous) {
			continue
		}
		if !slices.Contains(all, row.Door) {
			all = append(all, row.Door)
		}
		if row.Next != "" && ix.patterns.SameDirection(row.TransferLine, station, row.Next, transfer.Next) &&
			!slices.Contains(exact, row.Door) {
			exact = append(exact, row.Door)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	if len(all) > transferDoorsMax {
		return nil
	}
	return all
}
