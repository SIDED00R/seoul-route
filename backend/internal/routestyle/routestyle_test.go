package routestyle

import (
	"archive/zip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeZip(t *testing.T, routes string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gtfs.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	zipWriter := zip.NewWriter(file)
	writer, err := zipWriter.Create("routes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(routes)); err != nil {
		t.Fatal(err)
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	// 색 없는 노선(파일럿 잔여·유형 밖 버스)은 빼 앱이 기본 팔레트를 쓰게 한다.
	t.Run("routes_with_color_kept_and_colorless_dropped", func(t *testing.T) {
		path := writeZip(t, "route_id,agency_id,route_short_name,route_long_name,route_type,route_color,route_text_color\n"+
			"M_2,A_SEOULMETRO,2호선,2호선,1,00A84D,FFFFFF\n"+
			"K_WS,A_UI,우이신설,우이신설,1,B0CE18,000000\n"+
			"B_100100047,A_SEOULBUS,402,a ~ b,3,0068B7,FFFFFF\n"+
			"B_999,A_SEOULBUS,999,a ~ b,3,,\n")
		got, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]Style{
			"M_2":         {Color: "00A84D", TextColor: "FFFFFF"},
			"K_WS":        {Color: "B0CE18", TextColor: "000000"},
			"B_100100047": {Color: "0068B7", TextColor: "FFFFFF"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Load = %v, want %v", got, want)
		}
	})
}
