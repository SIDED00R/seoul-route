package seoulmetro

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoad(t *testing.T) {
	csv := "\xef\xbb\xbf\"고유번호\",\"호선\",\"역사코드\",\"역사명\",\"주중주말\",\"방향\",\"급행여부\",\"열차코드\"," +
		"\"열차도착시간\",\"열차출발시간\",\"출발역\",\"도착역\"\n" +
		"1,\"7\",\"2732\",강남구청,DAY,DOWN,\"0\",7006,\"05:41:30\",\"05:41:50\",청담,온수\n" +
		"2,\"7\",\"2731\",청담,DAY,DOWN,\"0\",7006,,\"05:39:00\",청담,온수\n" +
		"3,\"7\",\"2733\",학동,DAY,DOWN,\"0\",7006,\"05:43:20\",,청담,온수\n" +
		"4,\"9\",\"4101\",개화,SAT,UP,\"1\",9502,,\"23:58:00\",개화,중앙보훈병원\n" +
		"5,\"9\",\"4103\",김포공항,SAT,UP,\"1\",9502,\"24:03:00\",,개화,중앙보훈병원\n" +
		"6,\"1\",\"1001\",서울역,DAY,DOWN,\"0\",K1001,\"00:00:00\",\"05:31:30\",청량리,인천\n" + // 일반: 도착 결측
		"7,\"1\",\"1002\",남영,DAY,DOWN,\"0\",K1001,\"00:00:00\",\"00:00:00\",청량리,인천\n" + // 둘 다 결측 → 정차 제외
		"8,\"1\",\"1003\",용산,DAY,DOWN,\"0\",K1001,\"05:34:00\",\"00:00:00\",청량리,인천\n" + // 일반: 출발 결측
		"9,\"1\",\"1004\",노량진,DAY,DOWN,\"0\",K1001,\"05:38:00\",\"05:38:30\",청량리,인천\n" +
		"10,\"1\",\"1001\",서울역,DAY,DOWN,\"1\",K1902,,\"06:00:00\",서울역,천안\n" + // 급행 기점
		"11,\"1\",\"1005\",영등포,DAY,DOWN,\"1\",K1902,\"00:00:00\",\"06:10:00\",서울역,천안\n" + // 급행 통과역 → 제외
		"12,\"1\",\"1007\",안양,DAY,DOWN,\"1\",K1902,\"06:20:00\",\"06:20:30\",서울역,천안\n" +
		"13,\"5\",\"2555\",둔촌동,DAY,DOWN,\"0\",5917,,\"09:43:40\",둔촌동,상일동\n" + // 회송: 기점과 종점만 있다
		"14,\"5\",\"2554\",상일동,DAY,DOWN,\"0\",5917,\"09:52:40\",,둔촌동,상일동\n"
	path := filepath.Join(t.TempDir(), "t.csv")
	if err := os.WriteFile(path, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	timetable, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(timetable.Trains) != 4 || timetable.DeadheadCount != 1 {
		t.Fatalf("Trains = %+v, DeadheadCount = %d, want 회송을 뺀 4 trains, 1", timetable.Trains, timetable.DeadheadCount)
	}
	// 행 순서가 뒤섞여 있어도 (호선, 요일, 열차코드) 로 묶고 시각순으로 정렬한다. 기점은 도착 없음, 종점은 출발 없음.
	t.Run("shuffled_rows_grouped_into_train_sorted_by_time", func(t *testing.T) {
		checkLoadShuffledRowsGroupedIntoTrain(t, timetable)
	})
	t.Run("normal_train_zero_time_treated_as_missing", func(t *testing.T) {
		checkLoadNormalTrainZeroTimeTreatedAsMissing(t, timetable)
	})
	t.Run("express_one_sided_zero_time_dropped_as_passing", func(t *testing.T) {
		checkLoadExpressOneSidedZeroTimeDroppedAsPassing(t, timetable)
	})
	t.Run("missing_required_column_returns_error", checkLoadMissingRequiredColumnReturnsError)
}

func checkLoadShuffledRowsGroupedIntoTrain(t *testing.T, timetable *Timetable) {
	want := Train{Line: "7", Day: "DAY", Code: "7006", Direction: "DOWN", Destination: "온수", Stops: []StopTime{
		{Code: "2731", Name: "청담", Departure: "05:39:00"},
		{Code: "2732", Name: "강남구청", Arrival: "05:41:30", Departure: "05:41:50"},
		{Code: "2733", Name: "학동", Arrival: "05:43:20"}}}
	if !reflect.DeepEqual(timetable.Trains[2], want) {
		t.Errorf("Trains[2] = %+v, want %+v", timetable.Trains[2], want)
	}
}

func checkLoadNormalTrainZeroTimeTreatedAsMissing(t *testing.T, timetable *Timetable) {
	want := Train{Line: "1", Day: "DAY", Code: "K1001", Direction: "DOWN", Destination: "인천", Stops: []StopTime{
		{Code: "1001", Name: "서울역", Departure: "05:31:30"}, {Code: "1003", Name: "용산", Arrival: "05:34:00"},
		{Code: "1004", Name: "노량진", Arrival: "05:38:00", Departure: "05:38:30"}}}
	if !reflect.DeepEqual(timetable.Trains[0], want) || timetable.NoTimeCount != 1 {
		t.Errorf("Trains[0] = %+v, NoTimeCount = %d, want %+v, 1", timetable.Trains[0], timetable.NoTimeCount, want)
	}
}

func checkLoadExpressOneSidedZeroTimeDroppedAsPassing(t *testing.T, timetable *Timetable) {
	want := Train{Line: "1", Day: "DAY", Code: "K1902", Direction: "DOWN", Express: true, Destination: "천안",
		Stops: []StopTime{{Code: "1001", Name: "서울역", Departure: "06:00:00"},
			{Code: "1007", Name: "안양", Arrival: "06:20:00", Departure: "06:20:30"}}}
	if !reflect.DeepEqual(timetable.Trains[1], want) || timetable.PassingCount != 1 {
		t.Errorf("Trains[1] = %+v, PassingCount = %d, want %+v, 1", timetable.Trains[1], timetable.PassingCount, want)
	}
}

func checkLoadMissingRequiredColumnReturnsError(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.csv")
	if err := os.WriteFile(bad, []byte("호선,역사코드\n1,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(bad); err == nil {
		t.Errorf("Load = %+v, want error", got)
	}
}
