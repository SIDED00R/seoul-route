package seoulbus

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestClientRoutePath(t *testing.T) {
	// 캐시가 있으면 API 를 부르지 않고 그 본문을 읽는다. 점은 no 순으로 정렬한다.
	t.Run("cached_points_sorted_by_number", func(t *testing.T) {
		directory := t.TempDir()
		body := `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[` +
			`{"no":"10","gpsX":"127.002","gpsY":"37.502"},{"no":"2","gpsX":"127.001","gpsY":"37.501"},` +
			`{"no":"1","gpsX":"127.000","gpsY":"37.500"}]}}`
		if err := os.WriteFile(filepath.Join(directory, "path_100.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := New("", directory).RoutePath("100")
		want := []PathPoint{
			{No: "1", Longitude: "127.000", Latitude: "37.500"},
			{No: "2", Longitude: "127.001", Latitude: "37.501"},
			{No: "10", Longitude: "127.002", Latitude: "37.502"},
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("RoutePath = %+v, %v, want %+v", got, err, want)
		}
	})
	// headerCd 4 는 결과 없음이다(경로가 없는 노선).
	t.Run("header_code_4_returns_empty_path", func(t *testing.T) {
		client := clientReturning(t.TempDir(), http.StatusOK, `{"msgHeader":{"headerCd":"4"},"msgBody":{"itemList":null}}`)
		if got, err := client.RoutePath("200"); err != nil || len(got) != 0 {
			t.Errorf("RoutePath = %+v, %v, want empty path", got, err)
		}
	})
}
