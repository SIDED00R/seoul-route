package osm

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadStations(t *testing.T) {
	t.Run("bom_header_rows_become_stations", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "s.csv")
		if err := os.WriteFile(p, []byte("\xef\xbb\xbflat,lon,name\n37.497900,127.027600,강남\n37.500600,127.036400,\n"),
			0o644); err != nil {
			t.Fatal(err)
		}
		got, err := LoadStations(p)
		want := []Station{{Lat: 37.4979, Lon: 127.0276, Name: "강남"}, {Lat: 37.5006, Lon: 127.0364}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("LoadStations = %+v, %v, want %+v", got, err, want)
		}
	})
	t.Run("missing_name_column_returns_error", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "s.csv")
		if err := os.WriteFile(p, []byte("lat,lon\n37.5,127.0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := LoadStations(p); err == nil {
			t.Errorf("LoadStations = %+v, want error", got)
		}
	})
}
