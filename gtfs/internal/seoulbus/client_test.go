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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func clientReturning(dir string, status int, body string) *Client {
	c := New("k", dir)
	c.MinGap = 0
	c.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	return c
}

const oldStops = `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","stationNm":"OLD"}]}}`

func TestClientStopsByRoute(t *testing.T) {
	// 노선 단위 401 JSON 은 받기 전체를 멈추는 ErrQuota 가 아니라 상태가 보이는 노선 오류다. 이전 캐시는 그대로 남는다.
	t.Run("non_2xx_response_returns_route_error_and_keeps_cache", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "stops_100.json")
		if err := os.WriteFile(p, []byte(oldStops), 0o644); err != nil {
			t.Fatal(err)
		}
		c := clientReturning(dir, http.StatusUnauthorized,
			`{"error":"Unauthorized","message":"유효하지 않은 서비스키입니다: 등록되지 않은 서비스키","status":401}`)
		c.Refetch = true
		stops, err := c.StopsByRoute("100")
		if err == nil || errors.Is(err, ErrQuota) || !strings.Contains(err.Error(), "getStaionByRoute: HTTP 401 ") {
			t.Errorf("StopsByRoute = %+v, %v, want route error with HTTP 401", stops, err)
		}
		if b, _ := os.ReadFile(p); string(b) != oldStops {
			t.Errorf("cache = %s, want %s", b, oldStops)
		}
	})
	t.Run("refetch_success_overwrites_cache_without_temp_file", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "stops_100.json")
		if err := os.WriteFile(p, []byte(oldStops), 0o644); err != nil {
			t.Fatal(err)
		}
		newStops := strings.Replace(oldStops, "OLD", "NEW", 1)
		c := clientReturning(dir, http.StatusOK, newStops)
		c.Refetch = true
		stops, err := c.StopsByRoute("100")
		if want := []Stop{{Seq: "1", Name: "NEW"}}; err != nil || !reflect.DeepEqual(stops, want) {
			t.Fatalf("StopsByRoute = %+v, %v, want %+v", stops, err, want)
		}
		if b, _ := os.ReadFile(p); string(b) != newStops {
			t.Errorf("cache = %s, want %s", b, newStops)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("cache dir = %v, want only stops_100.json", entries)
		}
	})
}
