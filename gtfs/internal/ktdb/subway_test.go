package ktdb

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// 파일럿 형식의 소형 데이터셋. routes.txt 에는 BOM 을 붙여 실제 파일과 같게 한다.
func writeFixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	files := map[string]string{
		"routes.txt": "\xef\xbb\xbfroute_id,agency_id,route_short_name,route_long_name,route_type\n" +
			"RR_1,A1,1호선,-,1\nBR_9,A1,9,-,0\nRR_KTX,A1,KTX,-,6\n",
		"stops.txt": "\xef\xbb\xbfstop_id,stop_name,stop_lat,stop_lon\n" +
			"RS_A,서울역,37.5547,126.9707\nRS_B,시청,37.5641,126.9770\n" +
			"RS_FAR,춘천,37.8850,127.7170\nBS_1,버스정류장,37.55,126.97\n",
		"trips.txt": "\xef\xbb\xbfroute_id,service_id,trip_id\n" +
			"RR_1,B1,RR_1_Ord001\nRR_1,B1,RR_1_Ord002\nBR_9,B1,BR_9_Ord001\nRR_KTX,B1,RR_KTX_Ord001\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence,pickup_type,drop_off_type,timepoint\n" +
			"RR_1_Ord001,05:00:00,05:00:00,RS_A,1,0,0,1\nRR_1_Ord001,05:03:00,05:03:00,RS_B,2,0,0,1\n" +
			"RR_1_Ord002,06:00:00,06:00:00,RS_FAR,1,0,0,1\n" + // bbox 밖만 지나는 trip → 제외
			"BR_9_Ord001,05:00:00,05:00:00,BS_1,1,0,0,1\n" + // 버스 → 제외
			"RR_KTX_Ord001,05:00:00,05:00:00,RS_A,1,0,0,1\n", // 고속철도(6) → 제외
		"transfers.txt": "\xef\xbb\xbffrom_stop_id,to_stop_id,transfer_type,min_transfer_time\n" +
			"RS_A,RS_B,2,120\nRS_A,RS_FAR,2,120\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}

func TestLoad(t *testing.T) {
	boundingBox := BoundingBox{MinLongitude: 126.70, MinLatitude: 37.38, MaxLongitude: 127.25, MaxLatitude: 37.75}
	// BOM 이 붙은 헤더도 route_id 로 읽혀야 한다.
	t.Run("bus_and_high_speed_routes_dropped", func(t *testing.T) {
		checkLoadBusAndHighSpeedRoutesDropped(t, boundingBox)
	})
	t.Run("trip_only_outside_bounding_box_dropped", func(t *testing.T) {
		checkLoadTripOnlyOutsideBoundingBoxDropped(t, boundingBox)
	})
	t.Run("transfer_to_dropped_stop_removed", func(t *testing.T) {
		checkLoadTransferToDroppedStopRemoved(t, boundingBox)
	})
}

func checkLoadBusAndHighSpeedRoutesDropped(t *testing.T, boundingBox BoundingBox) {
	subway, err := Load(writeFixture(t), boundingBox)
	if err != nil {
		t.Fatal(err)
	}
	want := []Row{{"route_id": "RR_1", "agency_id": "A1", "route_short_name": "1호선", "route_long_name": "-",
		"route_type": "1"}}
	if !reflect.DeepEqual(subway.Routes, want) {
		t.Errorf("Routes = %v, want %v", subway.Routes, want)
	}
}

func checkLoadTripOnlyOutsideBoundingBoxDropped(t *testing.T, boundingBox BoundingBox) {
	subway, err := Load(writeFixture(t), boundingBox)
	if err != nil {
		t.Fatal(err)
	}
	trips := []Row{{"route_id": "RR_1", "service_id": "B1", "trip_id": "RR_1_Ord001"}}
	stopTimes := []Row{
		{"trip_id": "RR_1_Ord001", "arrival_time": "05:00:00", "departure_time": "05:00:00", "stop_id": "RS_A",
			"stop_sequence": "1", "pickup_type": "0", "drop_off_type": "0", "timepoint": "1"},
		{"trip_id": "RR_1_Ord001", "arrival_time": "05:03:00", "departure_time": "05:03:00", "stop_id": "RS_B",
			"stop_sequence": "2", "pickup_type": "0", "drop_off_type": "0", "timepoint": "1"},
	}
	if !reflect.DeepEqual(subway.Trips, trips) || !reflect.DeepEqual(subway.StopTimes, stopTimes) ||
		len(subway.Stops) != 2 {
		t.Errorf("Trips = %v, StopTimes = %v, Stops = %v, want %v, %v, 2 stops",
			subway.Trips, subway.StopTimes, subway.Stops, trips, stopTimes)
	}
}

func checkLoadTransferToDroppedStopRemoved(t *testing.T, boundingBox BoundingBox) {
	subway, err := Load(writeFixture(t), boundingBox)
	if err != nil {
		t.Fatal(err)
	}
	want := []Row{{"from_stop_id": "RS_A", "to_stop_id": "RS_B", "transfer_type": "2", "min_transfer_time": "120"}}
	if !reflect.DeepEqual(subway.Transfers, want) {
		t.Errorf("Transfers = %v, want %v", subway.Transfers, want)
	}
}
