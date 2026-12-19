package osm

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadRailWays(t *testing.T) {
	// 같은 선로(way 10)가 노선마다 따로 온다.
	t.Run("rows_grouped_by_ref_and_way", checkLoadRailWaysRowsGroupedByReferenceAndWay)
	t.Run("missing_node_id_column_returns_error", checkLoadRailWaysMissingNodeIDColumnReturnsError)
	t.Run("non_numeric_way_id_returns_error", checkLoadRailWaysNonNumericWayIDReturnsError)
}

func checkLoadRailWaysRowsGroupedByReferenceAndWay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.csv")
	body := "ref,way_id,seq,node_id,lat,lon\n" +
		"2,10,0,100,37.500000,127.000000\n2,10,1,101,37.501000,127.000000\n" +
		"2,11,0,101,37.501000,127.000000\n2,11,1,102,37.502000,127.000000\n" +
		"경의·중앙,10,0,100,37.500000,127.000000\n경의·중앙,10,1,101,37.501000,127.000000\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRailWays(path)
	want := []RailWay{
		{
			Reference: "2",
			ID:        10,
			Nodes:     []RailNode{{ID: 100, Latitude: 37.5, Longitude: 127.0}, {ID: 101, Latitude: 37.501, Longitude: 127.0}},
		},
		{
			Reference: "2",
			ID:        11,
			Nodes:     []RailNode{{ID: 101, Latitude: 37.501, Longitude: 127.0}, {ID: 102, Latitude: 37.502, Longitude: 127.0}},
		},
		{
			Reference: "경의·중앙",
			ID:        10,
			Nodes:     []RailNode{{ID: 100, Latitude: 37.5, Longitude: 127.0}, {ID: 101, Latitude: 37.501, Longitude: 127.0}},
		},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadRailWays = %+v, %v, want %+v", got, err, want)
	}
}

func checkLoadRailWaysMissingNodeIDColumnReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.csv")
	if err := os.WriteFile(path, []byte("ref,way_id,lat,lon\n2,10,1,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadRailWays(path); err == nil {
		t.Errorf("LoadRailWays = %+v, want error", got)
	}
}

func checkLoadRailWaysNonNumericWayIDReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.csv")
	if err := os.WriteFile(path, []byte("ref,way_id,seq,node_id,lat,lon\n2,x,0,100,37.5,127.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadRailWays(path); err == nil {
		t.Errorf("LoadRailWays = %+v, want error", got)
	}
}
