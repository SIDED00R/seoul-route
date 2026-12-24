package seoulbus

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const oldStops = `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","stationNm":"OLD"}]}}`

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func clientReturning(directory string, status int, body string) *Client {
	client := New("k", directory)
	client.MinGap = 0
	client.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	return client
}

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
			{Sequence: "1", Longitude: "127.000", Latitude: "37.500"},
			{Sequence: "2", Longitude: "127.001", Latitude: "37.501"},
			{Sequence: "10", Longitude: "127.002", Latitude: "37.502"},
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

func TestClientStopsByRoute(t *testing.T) {
	// 노선 단위 401 JSON 은 받기 전체를 멈추는 ErrQuota 가 아니라 상태가 보이는 노선 오류다. 이전 캐시는 그대로 남는다.
	t.Run("non_2xx_response_returns_route_error_and_keeps_cache", func(t *testing.T) {
		directory := t.TempDir()
		path := filepath.Join(directory, "stops_100.json")
		if err := os.WriteFile(path, []byte(oldStops), 0o644); err != nil {
			t.Fatal(err)
		}
		client := clientReturning(directory, http.StatusUnauthorized,
			`{"error":"Unauthorized","message":"유효하지 않은 서비스키입니다: 등록되지 않은 서비스키","status":401}`)
		client.Refetch = true
		stops, err := client.StopsByRoute("100")
		if err == nil || errors.Is(err, ErrQuota) || !strings.Contains(err.Error(), "getStaionByRoute: HTTP 401 ") {
			t.Errorf("StopsByRoute = %+v, %v, want route error with HTTP 401", stops, err)
		}
		if data, _ := os.ReadFile(path); string(data) != oldStops {
			t.Errorf("cache = %s, want %s", data, oldStops)
		}
	})
	t.Run("refetch_success_overwrites_cache_without_temp_file", func(t *testing.T) {
		directory := t.TempDir()
		path := filepath.Join(directory, "stops_100.json")
		if err := os.WriteFile(path, []byte(oldStops), 0o644); err != nil {
			t.Fatal(err)
		}
		newStops := strings.Replace(oldStops, "OLD", "NEW", 1)
		client := clientReturning(directory, http.StatusOK, newStops)
		client.Refetch = true
		stops, err := client.StopsByRoute("100")
		if want := []Stop{{Sequence: "1", Name: "NEW"}}; err != nil || !reflect.DeepEqual(stops, want) {
			t.Fatalf("StopsByRoute = %+v, %v, want %+v", stops, err, want)
		}
		if data, _ := os.ReadFile(path); string(data) != newStops {
			t.Errorf("cache = %s, want %s", data, newStops)
		}
		if entries, _ := os.ReadDir(directory); len(entries) != 1 {
			t.Errorf("cache dir = %v, want only stops_100.json", entries)
		}
	})
}
