package ktdb

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// 원본 좌표가 from 과 같으면 to 로 바꾸고, 다르거나 stop 이 없으면 그대로 두고 알린다.
func TestFixStopCoords(t *testing.T) {
	fixes := []coordFix{
		{"RS_1", [2]float64{37.5, 127.0}, [2]float64{37.6, 127.1}},
		{"RS_2", [2]float64{37.5, 127.0}, [2]float64{37.6, 127.1}},
		{"RS_3", [2]float64{37.5, 127.0}, [2]float64{37.6, 127.1}},
		{"RS_4", [2]float64{37.5, 127.0}, [2]float64{37.6, 127.1}},
		{"RS_5", [2]float64{37.5, 127.0}, [2]float64{37.6, 127.1}},
	}
	stops := []Row{
		{"stop_id": "RS_1", "stop_lat": "37.500000000", "stop_lon": "127.000000000"},
		{"stop_id": "RS_2", "stop_lat": "37.600000000", "stop_lon": "127.100000000"}, // 원본이 이미 고쳐짐
		{"stop_id": "RS_4", "stop_lat": "37.500000000", "stop_lon": "127.200000000"}, // 위도만 같다
		{"stop_id": "RS_5", "stop_lat": "37.700000000", "stop_lon": "127.000000000"}, // 경도만 같다
	}
	missed := fixStopCoords(stops, fixes)
	if stops[0]["stop_lat"] != "37.600000" || stops[0]["stop_lon"] != "127.100000" {
		t.Errorf("RS_1=%v", stops[0])
	}
	for i, want := range map[int][2]string{1: {"37.600000000", "127.100000000"}, 2: {"37.500000000", "127.200000000"},
		3: {"37.700000000", "127.000000000"}} {
		if stops[i]["stop_lat"] != want[0] || stops[i]["stop_lon"] != want[1] {
			t.Errorf("%s 는 그대로여야: %v", stops[i]["stop_id"], stops[i])
		}
	}
	if !reflect.DeepEqual(missed, []string{"RS_2", "RS_3", "RS_4", "RS_5"}) {
		t.Errorf("missed=%v", missed)
	}
}

// Load 가 보정을 거쳐 Stops 를 돌려준다. 파일럿 도봉 행은 도봉산 자리에서 도봉 자리로 옮겨지고, 픽스처에 없는
// 도봉산(1호선)은 적용하지 못한 보정으로 남는다.
func TestLoadAppliesStopCoordFixes(t *testing.T) {
	dir := writeFixture(t)
	stops := "\xef\xbb\xbfstop_id,stop_name,stop_lat,stop_lon\n" +
		"RS_A,서울역,37.5547,126.9707\nRS_B,시청,37.5641,126.9770\n" +
		"RS_ACC1_S-1-1902,도봉,37.689590000,127.046060000\n"
	stopTimes := "trip_id,arrival_time,departure_time,stop_id,stop_sequence,pickup_type,drop_off_type,timepoint\n" +
		"RR_1_Ord001,05:00:00,05:00:00,RS_A,1,0,0,1\nRR_1_Ord001,05:03:00,05:03:00,RS_B,2,0,0,1\n" +
		"RR_1_Ord001,05:30:00,05:30:00,RS_ACC1_S-1-1902,3,0,0,1\n"
	for name, body := range map[string]string{"stops.txt": stops, "stop_times.txt": stopTimes} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Load(dir, BBox{MinLon: 126.70, MinLat: 37.38, MaxLon: 127.25, MaxLat: 37.75})
	if err != nil {
		t.Fatal(err)
	}
	var dobong Row
	for _, r := range s.Stops {
		if r["stop_id"] == "RS_ACC1_S-1-1902" {
			dobong = r
		}
	}
	if dobong == nil || dobong["stop_lat"] != "37.679059" || dobong["stop_lon"] != "127.045495" {
		t.Fatalf("도봉=%v", dobong)
	}
	if !reflect.DeepEqual(s.CoordFixMissed, []string{"RS_ACC1_S-1-1903"}) {
		t.Fatalf("CoordFixMissed=%v", s.CoordFixMissed)
	}
}
