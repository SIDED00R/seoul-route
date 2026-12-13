package osm

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadEntrances(t *testing.T) {
	t.Run("csv_rows_become_entrances", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "e.csv")
		if err := os.WriteFile(path, []byte("lat,lon,ref,name\n37.497900,127.027600,3,강남역 3번출구\n37.500600,127.036400,,\n"),
			0o644); err != nil {
			t.Fatal(err)
		}
		got, err := LoadEntrances(path)
		want := []Entrance{
			{Latitude: 37.4979, Longitude: 127.0276, Reference: "3", Name: "강남역 3번출구"},
			{Latitude: 37.5006, Longitude: 127.0364},
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("LoadEntrances = %+v, %v, want %+v", got, err, want)
		}
	})
	t.Run("missing_ref_and_name_columns_returns_error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "e.csv")
		if err := os.WriteFile(path, []byte("lat,lon\n1,2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := LoadEntrances(path); err == nil {
			t.Errorf("LoadEntrances = %+v, want error", got)
		}
	})
}
