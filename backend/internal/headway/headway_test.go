package headway

import (
	"archive/zip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "g.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()
	return p
}

func TestLoad(t *testing.T) {
	t.Run("route_headway_is_shortest_and_skips_bad_rows", func(t *testing.T) {
		const utf8BOM = "\xef\xbb\xbf"
		p := writeZip(t, map[string]string{
			"trips.txt": utf8BOM + `route_id,service_id,trip_id
B_1,ALL,B_1_T
B_2,ALL,B_2_T
RR_9,ALL,RR_9_1
`,
			"frequencies.txt": `trip_id,start_time,end_time,headway_secs,exact_times
B_1_T,04:00:00,09:00:00,540,1
B_1_T,09:00:00,23:00:00,720,1
B_2_T,05:00:00,23:00:00,abc,1
X_T,05:00:00,23:00:00,600,1
`,
		})
		h, err := Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[string]int{"B_1": 540}; !reflect.DeepEqual(h, want) {
			t.Fatalf("Load = %v, want %v", h, want)
		}
	})
}
