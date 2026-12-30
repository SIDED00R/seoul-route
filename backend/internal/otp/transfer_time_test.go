package otp

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// writeTransfersZip 은 transfers.txt 하나만 든 GTFS zip 의 경로다. 종로3가 1→5호선은 380초, 3→5호선은 행이 없다.
func writeTransfersZip(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gtfs.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	entry, err := archive.Create("transfers.txt")
	if err != nil {
		t.Fatal(err)
	}
	entry.Write([]byte("from_stop_id,to_stop_id,transfer_type,min_transfer_time\nRS_1,RS_5,2,260\n"))
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

const subwayLegJSON = `{"mode":"SUBWAY","transitLeg":true},`

// 지하철에서 내려 걷는 역 안 통로 leg 의 소요는 transfers.txt 값 + 여유 120초이고, 행이 없으면 OTP 가 준 통로 시간(99초) +
// 120초다. 첫 leg 인 통로, 출입구로 나갔다 들어오는 환승 도보, transfers.txt 를 못 읽은 때의 통로는 OTP 값 그대로다.
func TestPlanSetsTransferTimes(t *testing.T) {
	transfers, err := LoadTransferTimes(writeTransfersZip(t))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, before, from, direction string
		transfers                     TransferTimes
		seconds                       float64
		end                           string
	}{
		{"transfer_row_plus_slack", subwayLegJSON, "RS_1", "DEPART", transfers, 380, "2026-09-18T09:06:20+09:00"},
		{"without_row_passage_plus_slack", subwayLegJSON, "RS_3", "DEPART", transfers, 219, "2026-09-18T09:03:39+09:00"},
		{"walk_through_exit_unchanged", subwayLegJSON, "RS_1", "EXIT_STATION", transfers, 99, "2026-09-18T09:01:39+09:00"},
		{"first_leg_unchanged", "", "RS_1", "DEPART", transfers, 99, "2026-09-18T09:01:39+09:00"},
		{"without_table_unchanged", subwayLegJSON, "RS_1", "DEPART", nil, 99, "2026-09-18T09:01:39+09:00"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(`{"data":{"planConnection":{"edges":[{"node":{"legs":[` + testCase.before + `
				  {"mode":"WALK","duration":99,
				  "start":{"scheduledTime":"2026-09-18T09:00:00+09:00"},"end":{"scheduledTime":"2026-09-18T09:01:39+09:00"},
				  "steps":[{"relativeDirection":"` + testCase.direction + `"}],
				  "from":{"stop":{"gtfsId":"seoul:` + testCase.from + `","parentStation":{"gtfsId":"seoul:ST_종로3가"}}},
				  "to":{"stop":{"gtfsId":"seoul:RS_5","parentStation":{"gtfsId":"seoul:ST_종로3가"}}}}]}}]}}}`))
			}))
			defer upstream.Close()
			client := &Client{URL: upstream.URL, HTTP: upstream.Client(), TransferTimes: testCase.transfers}
			itineraries, err := client.Plan(context.Background(), Request{})
			if err != nil {
				t.Fatal(err)
			}
			leg := itineraries[0].Legs[len(itineraries[0].Legs)-1]
			if leg.DurationSeconds != testCase.seconds || leg.End != testCase.end {
				t.Errorf("DurationSeconds = %v, End = %s, want %v, %s", leg.DurationSeconds, leg.End, testCase.seconds,
					testCase.end)
			}
		})
	}
}
