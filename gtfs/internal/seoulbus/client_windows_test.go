package seoulbus

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Windows 에서 Go 는 파일을 FILE_SHARE_DELETE 없이 열어, 열려 있는 파일로는 이름을 바꿀 수 없다(덮어쓰기 열기는 된다 —
// 그 자리에 바로 덮어썼다면 잘려 새 내용이 된다). 그래서 이 파일은 Windows 에서만 돈다.
func TestClientStopsByRouteWindows(t *testing.T) {
	t.Run("open_cache_file_fails_refetch_and_keeps_cache_without_temp_file", func(t *testing.T) {
		directory := t.TempDir()
		path := filepath.Join(directory, "stops_100.json")
		if err := os.WriteFile(path, []byte(oldStops), 0o644); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		client := clientReturning(directory, http.StatusOK, strings.Replace(oldStops, "OLD", "NEW", 1))
		client.Refetch = true
		stops, err := client.StopsByRoute("100")
		file.Close()
		if err == nil {
			t.Errorf("StopsByRoute = %+v, nil, want rename error", stops)
		}
		if data, _ := os.ReadFile(path); string(data) != oldStops {
			t.Errorf("cache = %s, want %s", data, oldStops)
		}
		if entries, _ := os.ReadDir(directory); len(entries) != 1 {
			t.Errorf("cache dir = %v, want only stops_100.json", entries)
		}
	})
}
