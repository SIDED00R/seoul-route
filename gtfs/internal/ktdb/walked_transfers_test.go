package ktdb

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

const (
	dangsan2, dangsan9   = "RS_ACC1_S-1-0237", "RS_ACC1_S-1-4113"
	bokjeongK, bokjeong8 = "RS_ACC1_S-1-1031", "RS_ACC1_S-1-2821"
)

// loadDangsanBokjeong 은 당산 2↔9호선(5분) 환승이 두 방향, 복정 수인분당↔8호선(0.5~1.5분) 환승이 한 방향 있고 다른
// 환승은 없는 파일럿을 Load 한다.
func loadDangsanBokjeong(t *testing.T) *Subway {
	t.Helper()
	directory := writeFixture(t)
	files := map[string]string{
		"stops.txt": "\xef\xbb\xbfstop_id,stop_name,stop_lat,stop_lon\n" +
			dangsan2 + ",당산(2호선),37.5349,126.9026\n" + dangsan9 + ",당산(9호선),37.5338,126.9020\n" +
			bokjeongK + ",복정(수인분당선),37.4700,127.1267\n" + bokjeong8 + ",복정(8호선),37.4700,127.1267\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence,pickup_type,drop_off_type,timepoint\n" +
			"RR_1_Ord001,05:00:00,05:00:00," + dangsan2 + ",1,0,0,1\n" +
			"RR_1_Ord001,05:03:00,05:03:00," + dangsan9 + ",2,0,0,1\n" +
			"RR_1_Ord001,05:30:00,05:30:00," + bokjeongK + ",3,0,0,1\n" +
			"RR_1_Ord001,05:33:00,05:33:00," + bokjeong8 + ",4,0,0,1\n",
		"transfers.txt": "\xef\xbb\xbffrom_stop_id,to_stop_id,transfer_type,min_transfer_time\n" +
			dangsan2 + "," + dangsan9 + ",2,88\n" + dangsan9 + "," + dangsan2 + ",2,88\n" +
			bokjeong8 + "," + bokjeongK + ",2,60\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bounds := BoundingBox{MinLongitude: 126.70, MinLatitude: 37.38, MaxLongitude: 127.25, MaxLatitude: 37.75}
	subway, err := Load(directory, bounds)
	if err != nil {
		t.Fatal(err)
	}
	return subway
}

// 시속 5km 로 잰 분을 1.23m/s 로 바꾸면 당산 339초, 복정 68초이고 여기서 여유 120초를 뺀다. 복정은 0 아래라 1초다.
func TestLoadAppliesWalkedTransfers(t *testing.T) {
	subway := loadDangsanBokjeong(t)
	want := []Row{
		{"from_stop_id": dangsan2, "to_stop_id": dangsan9, "transfer_type": "2", "min_transfer_time": "219"},
		{"from_stop_id": dangsan9, "to_stop_id": dangsan2, "transfer_type": "2", "min_transfer_time": "219"},
		{"from_stop_id": bokjeong8, "to_stop_id": bokjeongK, "transfer_type": "2", "min_transfer_time": "1"},
	}
	if !reflect.DeepEqual(subway.Transfers, want) {
		t.Errorf("Transfers = %v, want %v", subway.Transfers, want)
	}
	missed := subway.WalkedTransferMissed
	if len(missed) != len(walkedTransfers)-2 || slices.Contains(missed, dangsan2+"↔"+dangsan9) ||
		slices.Contains(missed, bokjeongK+"↔"+bokjeong8) {
		t.Errorf("WalkedTransferMissed = %v, want every pair but 당산 and 복정", missed)
	}
}
