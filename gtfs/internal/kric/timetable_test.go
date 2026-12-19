package kric

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, directory, name, body string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	directory := t.TempDir()
	stations := write(t, directory, "s.csv", "line,opr,ln_cd,ln_name,stin_cd,order,name,lat,lon\n"+
		"KJ,KR,K4,경의중앙,K112,3,서빙고,37.5196,126.9884\n"+
		"KJ,KR,K4,경의중앙,K110,1,용산,37.5299,126.9648\n"+
		"KJ,KR,K4,경의중앙,K111,2,이촌,37.5225,126.9738\n"+
		"WS,UI,UI,우이신설,S110,1,북한산우이,37.663,127.012\n")
	timetable := write(t, directory, "t.csv", "line,day,trn_no,stin_cd,arv,dep,org,tmn\n"+
		"KJ,8,K5003,K112,050830,050900,K110,K137\n"+
		"KJ,8,K5003,K110,,050100,K110,K137\n"+
		"KJ,8,K5003,K111,050400,050430,K110,K137\n"+
		"KJ,8,K5003,K111,050400,050430,K110,K137\n"+ // 같은 역 중복
		"KJ,9,K5166,K112,000500,000530,K126,K110\n"+ // 자정 이후
		"KJ,9,K5166,K110,001100,,K126,K110\n"+
		"WS,7,1508,S110,,060000,S110,S122\n"+
		"XX,8,1,K110,,050000,K110,K111\n") // 역 파일에 없는 노선은 무시
	got, err := Load(stations, timetable)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("stations_sorted_by_order_and_saturday_rows_flag_line", func(t *testing.T) {
		checkLoadStationsSortedByOrder(t, got)
	})
	// 행이 열차 순이 아니어도 (노선, 요일, 열차번호)로 묶어 시각순으로 정렬한다. 자정 이후는 24:xx, 중복 정차는 뒤 것을 버린다.
	t.Run("rows_grouped_into_trains_sorted_by_time_without_duplicates", func(t *testing.T) {
		checkLoadRowsGroupedIntoTrains(t, got)
	})
	t.Run("missing_required_column_returns_error", func(t *testing.T) {
		checkLoadMissingRequiredColumnReturnsError(t, directory, timetable)
	})
}

func checkLoadStationsSortedByOrder(t *testing.T, got *Timetable) {
	want := map[string]*Line{
		"KJ": {Operator: "KR", Name: "경의중앙", Stations: []Station{
			{Code: "K110", Name: "용산", Order: 1, Latitude: 37.5299, Longitude: 126.9648},
			{Code: "K111", Name: "이촌", Order: 2, Latitude: 37.5225, Longitude: 126.9738},
			{Code: "K112", Name: "서빙고", Order: 3, Latitude: 37.5196, Longitude: 126.9884}}},
		"WS": {Operator: "UI", Name: "우이신설", HasSaturday: true, Stations: []Station{
			{Code: "S110", Name: "북한산우이", Order: 1, Latitude: 37.663, Longitude: 127.012}}},
	}
	if !reflect.DeepEqual(got.Lines, want) {
		t.Errorf("Lines = %+v, want %+v", got.Lines, want)
	}
}

func checkLoadRowsGroupedIntoTrains(t *testing.T, got *Timetable) {
	want := []Train{
		{Line: "KJ", Day: "8", No: "K5003", Terminal: "K137", Stops: []StopTime{
			{Code: "K110", Departure: "05:01:00"}, {Code: "K111", Arrival: "05:04:00", Departure: "05:04:30"},
			{Code: "K112", Arrival: "05:08:30", Departure: "05:09:00"}}},
		{Line: "KJ", Day: "9", No: "K5166", Terminal: "K110", Stops: []StopTime{
			{Code: "K112", Arrival: "24:05:00", Departure: "24:05:30"}, {Code: "K110", Arrival: "24:11:00"}}},
		{Line: "WS", Day: "7", No: "1508", Terminal: "S122", Stops: []StopTime{{Code: "S110", Departure: "06:00:00"}}},
	}
	if !reflect.DeepEqual(got.Trains, want) || got.DuplicateCount != 1 {
		t.Errorf("Trains = %+v, NDup = %d, want %+v, 1", got.Trains, got.DuplicateCount, want)
	}
}

func checkLoadMissingRequiredColumnReturnsError(t *testing.T, directory, timetable string) {
	if got, err := Load(write(t, directory, "bad.csv", "line,opr\n"), timetable); err == nil {
		t.Errorf("Load = %+v, want error", got)
	}
}
