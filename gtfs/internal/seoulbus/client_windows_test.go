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
		dir := t.TempDir()
		p := filepath.Join(dir, "stops_100.json")
		if err := os.WriteFile(p, []byte(oldStops), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		c := clientReturning(dir, http.StatusOK, strings.Replace(oldStops, "OLD", "NEW", 1))
		c.Refetch = true
		stops, err := c.StopsByRoute("100")
		f.Close()
		if err == nil {
			t.Errorf("StopsByRoute = %+v, nil, want rename error", stops)
		}
		if b, _ := os.ReadFile(p); string(b) != oldStops {
			t.Errorf("cache = %s, want %s", b, oldStops)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("cache dir = %v, want only stops_100.json", entries)
		}
	})
}
