package osm

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadStations(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.csv")
	os.WriteFile(p, []byte("\xef\xbb\xbflat,lon,name\n37.497900,127.027600,강남\n37.500600,127.036400,\n"), 0o644)
	got, err := LoadStations(p)
	if err != nil || len(got) != 2 {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if got[0].Name != "강남" || got[0].Lat != 37.4979 || got[0].Lon != 127.0276 || got[1].Name != "" {
		t.Fatalf("rows=%+v", got)
	}
	if _, err := LoadStations(filepath.Join(t.TempDir(), "none.csv")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("없는 파일은 ErrNotExist: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "b.csv")
	os.WriteFile(bad, []byte("lat,lon\n37.5,127.0\n"), 0o644)
	if _, err := LoadStations(bad); err == nil {
		t.Fatal("name 열이 없으면 오류")
	}
}
