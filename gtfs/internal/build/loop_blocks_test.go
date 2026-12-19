package build

import (
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

// at 은 도착·출발이 같은 정차다.
func at(code, clock string) seoulmetro.StopTime {
	return seoulmetro.StopTime{Code: code, Arrival: clock, Departure: clock}
}

func loopTrain(line, day, code string, stops ...seoulmetro.StopTime) seoulmetro.Train {
	return seoulmetro.Train{Line: line, Day: day, Code: code, Direction: "OUT", Destination: "성수", Stops: stops}
}

func TestLoopBlocks(t *testing.T) {
	subway := newLoopBlocksSubway()
	metro := newLoopBlocksMetro()
	t.Run("loop_station_arrival_and_next_departure_share_block", func(t *testing.T) {
		checkLoopBlocksLoopStationArrivalAndNextDepartureShareBlock(t, subway, metro)
	})
}

func newLoopBlocksSubway() *ktdb.Subway {
	return &ktdb.Subway{Stops: []ktdb.Row{
		{"stop_id": "RS_ACC1_S-1-0209", "stop_name": "한양대(2호선)", "stop_lat": "37.5555", "stop_lon": "127.0436"},
		{"stop_id": "RS_ACC1_S-1-0210", "stop_name": "뚝섬(2호선)", "stop_lat": "37.5474", "stop_lon": "127.0474"},
		{"stop_id": "RS_ACC1_S-1-0211", "stop_name": "성수(2호선)", "stop_lat": "37.5446", "stop_lon": "127.0560"},
		{"stop_id": "RS_ACC1_S-1-0212", "stop_name": "건대입구(2호선)", "stop_lat": "37.5404", "stop_lon": "127.0692"},
		{"stop_id": "RS_ACC1_S-1-0213", "stop_name": "구의(광진구청)(2호선)", "stop_lat": "37.5371", "stop_lon": "127.0857"},
		{"stop_id": "RS_ACC1_S-1-0244", "stop_name": "용답(2호선)", "stop_lat": "37.5617", "stop_lon": "127.0509"},
		{"stop_id": "RS_ACC1_S-1-2611", "stop_name": "새절(6호선)", "stop_lat": "37.5913", "stop_lon": "126.9136"},
		{"stop_id": "RS_ACC1_S-1-2612", "stop_name": "응암(6호선)", "stop_lat": "37.5986", "stop_lon": "126.9156"},
		{"stop_id": "RS_ACC1_S-1-2613", "stop_name": "역촌(6호선)", "stop_lat": "37.6062", "stop_lon": "126.9227"},
	}}
}

func newLoopBlocksMetro() *seoulmetro.Timetable {
	const hanyang, ttukseom, seongsu, konkuk, guui, yongdap = "0209", "0210", "0211", "0212", "0213", "0244"
	const saejeol, eungam, yeokchon = "2611", "2612", "2613"
	return &seoulmetro.Timetable{Trains: []seoulmetro.Train{
		// A 뚝섬→성수 08:00:30 도착 → B 08:01:30 성수→건대입구(이어짐). C 08:02:00 도 같은 방향이지만 B 가 먼저라 짝 없음.
		loopTrain("2", "DAY", "A", at(hanyang, "07:57:00"), at(ttukseom, "07:59:00"), at(seongsu, "08:00:30")),
		loopTrain("2", "DAY", "B", at(seongsu, "08:01:30"), at(konkuk, "08:03:00"), at(ttukseom, "09:29:00"),
			at(seongsu, "09:30:30")),
		loopTrain("2", "DAY", "C", at(seongsu, "08:02:00"), at(konkuk, "08:03:30")),
		// B 는 한 바퀴 돌아 09:30:30 성수 도착 → K 09:31:00(이어짐, A·B·K 가 한 block).
		loopTrain("2", "DAY", "K", at(seongsu, "09:31:00"), at(konkuk, "09:32:30")),
		// D 건대입구→성수 08:10:00 → E 08:11:00 성수→뚝섬(이어짐). F 08:10:30 은 성수→건대입구라 반대 방향.
		loopTrain("2", "DAY", "D", at(guui, "08:08:00"), at(konkuk, "08:09:00"), at(seongsu, "08:10:00")),
		loopTrain("2", "DAY", "E", at(seongsu, "08:11:00"), at(ttukseom, "08:12:30")),
		loopTrain("2", "DAY", "F", at(seongsu, "08:10:30"), at(konkuk, "08:12:00")),
		// G 는 3분 안에 이어지는 출발이 없다(H 는 4분 뒤) → 짝 없음.
		loopTrain("2", "DAY", "G", at(ttukseom, "11:59:00"), at(seongsu, "12:00:00")),
		loopTrain("2", "DAY", "H", at(seongsu, "12:04:00"), at(konkuk, "12:05:30")),
		// S 는 토요일 도착이라 평일 출발 B 와 잇지 않는다. Y 는 지선(용답)에서 들어와 대상이 아니다.
		loopTrain("2", "SAT", "S", at(ttukseom, "07:59:30"), at(seongsu, "08:01:00")),
		loopTrain("2", "DAY", "Y", at(yongdap, "08:00:00"), at(seongsu, "08:01:00")),
		// 6호선: P 새절→응암 10:00:00 도착 → Q 10:00:30 응암→역촌(이어짐). R 은 2호선 trip 이라 같은 시각·같은 역이어도 잇지 않는다.
		loopTrain("6", "DAY", "P", at(saejeol, "09:58:00"), at(eungam, "10:00:00")),
		loopTrain("2", "DAY", "R", at(eungam, "10:00:10"), at(yeokchon, "10:02:00")),
		loopTrain("6", "DAY", "Q", at(eungam, "10:00:30"), at(yeokchon, "10:02:30")),
	}}
}

func checkLoopBlocksLoopStationArrivalAndNextDepartureShareBlock(
	t *testing.T, subway *ktdb.Subway, metro *seoulmetro.Timetable) {
	out, _ := buildZip(t, inputs{subway: subway, metro: metro})
	want := `route_id,service_id,trip_id,trip_headsign,direction_id,shape_id,block_id
M_2,WEEKDAY,M_2_DAY_A,성수,1,,B_M_2_DAY_A
M_2,WEEKDAY,M_2_DAY_B,성수,1,,B_M_2_DAY_A
M_2,WEEKDAY,M_2_DAY_C,성수,1,,
M_2,WEEKDAY,M_2_DAY_K,성수,1,,B_M_2_DAY_A
M_2,WEEKDAY,M_2_DAY_D,성수,1,,B_M_2_DAY_D
M_2,WEEKDAY,M_2_DAY_E,성수,1,,B_M_2_DAY_D
M_2,WEEKDAY,M_2_DAY_F,성수,1,,
M_2,WEEKDAY,M_2_DAY_G,성수,1,,
M_2,WEEKDAY,M_2_DAY_H,성수,1,,
M_2,SAT,M_2_SAT_S,성수,1,,
M_2,WEEKDAY,M_2_DAY_Y,성수,1,,
M_6,WEEKDAY,M_6_DAY_P,성수,1,,B_M_6_DAY_P
M_2,WEEKDAY,M_2_DAY_R,성수,1,,
M_6,WEEKDAY,M_6_DAY_Q,성수,1,,B_M_6_DAY_P
`
	if got := zipText(t, out, "trips.txt"); got != want {
		t.Errorf("trips = %q, want %q", got, want)
	}
}
