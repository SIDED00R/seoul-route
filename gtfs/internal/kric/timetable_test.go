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
		"WS,UI,UI,우이신설,S110,1,북한산우이,37.663,127.012\n"+
		"SB,DX,D1,신분당,D1,1,신사,37.516,127.020\n")
	timetable := write(t, directory, "t.csv", "line,day,trn_no,stin_cd,arv,dep,org,tmn\n"+
		"KJ,8,K5003,K112,050830,050900,K110,K137\n"+
		"KJ,8,K5003,K110,,050100,K110,K137\n"+
		"KJ,8,K5003,K111,050400,050430,K110,K137\n"+
		"KJ,8,K5003,K111,050400,050430,K110,K137\n"+ // 같은 역 중복
		"KJ,9,K5166,K112,000500,000530,K126,K110\n"+ // 자정 이후
		"KJ,9,K5166,K110,001100,,K126,K110\n"+
		"KJ,9,K5701,K110,,235800,K110,K112\n"+
		"KJ,9,K5701,K111,,235900,K110,K112\n"+ // 급행 통과역
		"KJ,9,K5701,K113,,000000,K110,K112\n"+ // 자정 정각에 서는 역
		"KJ,9,K5701,K112,000300,,K110,K112\n"+
		"WS,7,1508,S122,,060000,S110,S122\n"+ // 기점과 종점이 뒤바뀌어 적혔다
		"WS,7,1508,S110,062000,,S110,S122\n"+
		"SB,8,SSA05,D2,060000,060030,D1,D3\n"+ // 노선 중간에서 시작한 첫 운행
		"SB,8,SSA05,D3,060300,,D1,D3\n"+
		"SB,8,SSA05,D3,060300,,D1,D3\n"+ // 똑같이 적힌 종점 행
		"SB,8,SSA05,D1,,070000,D1,D3\n"+
		"SB,8,SSA05,D2,070300,070330,D1,D3\n"+
		"SB,8,SSA05,D3,070600,,D1,D3\n"+
		"XX,8,1,K110,,050000,K110,K111\n") // 역 파일에 없는 노선은 무시
	got, err := Load(stations, timetable)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("stations_sorted_by_order_and_saturday_rows_flag_line", func(t *testing.T) {
		checkLoadStationsSortedByOrder(t, got)
	})
	// 행이 열차 순이 아니어도 (노선, 요일, 열차번호)로 묶어 시각순으로 정렬한다. 자정 이후는 24:xx, 중복 정차는 뒤 것을 버린다.
	// 신분당선은 한 번호로 여러 번 운행해, 나누지 않으면 둘째 운행부터 중복으로 버려진다.
	t.Run("rows_grouped_into_trains_sorted_by_time_without_duplicates", func(t *testing.T) {
		checkLoadRowsGroupedIntoTrains(t, got)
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
		"SB": {Operator: "DX", Name: "신분당", Stations: []Station{
			{Code: "D1", Name: "신사", Order: 1, Latitude: 37.516, Longitude: 127.020}}},
	}
	if !reflect.DeepEqual(got.Lines, want) {
		t.Errorf("Lines = %+v, want %+v", got.Lines, want)
	}
}

func checkLoadRowsGroupedIntoTrains(t *testing.T, got *Timetable) {
	want := []Train{
		{Line: "KJ", Day: "8", Number: "K5003", Terminal: "K112", Stops: []StopTime{
			{Code: "K110", Departure: "05:01:00"}, {Code: "K111", Arrival: "05:04:00", Departure: "05:04:30"},
			{Code: "K112", Arrival: "05:08:30", Departure: "05:09:00"}}},
		{Line: "KJ", Day: "9", Number: "K5166", Terminal: "K110", Stops: []StopTime{
			{Code: "K112", Arrival: "24:05:00", Departure: "24:05:30"}, {Code: "K110", Arrival: "24:11:00"}}},
		{Line: "KJ", Day: "9", Number: "K5701", Terminal: "K112", Stops: []StopTime{
			{Code: "K110", Departure: "23:58:00"}, {Code: "K113", Departure: "24:00:00"}, {Code: "K112", Arrival: "24:03:00"}}},
		{Line: "SB", Day: "8", Number: "SSA05", Terminal: "D3", Stops: []StopTime{
			{Code: "D2", Arrival: "06:00:00", Departure: "06:00:30"}, {Code: "D3", Arrival: "06:03:00"}}},
		{Line: "SB", Day: "8", Number: "SSA05-2", Terminal: "D3", Stops: []StopTime{
			{Code: "D1", Departure: "07:00:00"}, {Code: "D2", Arrival: "07:03:00", Departure: "07:03:30"},
			{Code: "D3", Arrival: "07:06:00"}}},
		{Line: "WS", Day: "7", Number: "1508", Terminal: "S110", Stops: []StopTime{
			{Code: "S122", Departure: "06:00:00"}, {Code: "S110", Arrival: "06:20:00"}}},
	}
	if !reflect.DeepEqual(got.Trains, want) || got.DuplicateCount != 2 || got.PassingCount != 1 {
		t.Errorf("Trains = %+v, 중복 %d, 통과 %d, want %+v, 2, 1", got.Trains, got.DuplicateCount, got.PassingCount, want)
	}
}
