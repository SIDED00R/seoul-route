package seoulbus

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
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

// 2xx 가 아닌 응답(노선 단위 401 JSON 등)은 상태가 보이는 노선 오류로 내고 캐시에 쓰지 않는다. 받기 전체를 멈추는
// ErrQuota 는 아니다.
func TestHTTPErrorIsRouteError(t *testing.T) {
	dir := t.TempDir()
	body := `{"error":"Unauthorized","message":"유효하지 않은 서비스키입니다: 등록되지 않은 서비스키","status":401}`
	_, err := clientReturning(dir, http.StatusUnauthorized, body).StopsByRoute("100")
	if err == nil || errors.Is(err, ErrQuota) || !strings.Contains(err.Error(), "getStaionByRoute: HTTP 401 ") {
		t.Errorf("err=%v", err)
	}
	if New("", dir).Cached("stops_100.json") {
		t.Error("오류 응답을 캐시에 썼다")
	}
}

// Refetch 면 캐시가 있어도 다시 받아 성공한 응답으로 덮어쓰고, 실패하면 이전 파일을 남긴다.
func TestRefetchOverwritesOnlyOnSuccess(t *testing.T) {
	dir := t.TempDir()
	old := `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","stationNm":"OLD"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "stops_100.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c := clientReturning(dir, http.StatusUnauthorized, `{"error":"Unauthorized","status":401}`)
	c.Refetch = true
	if _, err := c.StopsByRoute("100"); err == nil {
		t.Fatal("401 인데 오류가 없다")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "stops_100.json")); string(b) != old {
		t.Fatalf("실패했는데 캐시가 바뀌었다: %s", b)
	}
	c = clientReturning(dir, http.StatusOK, strings.Replace(old, "OLD", "NEW", 1))
	c.Refetch = true
	stops, err := c.StopsByRoute("100")
	if err != nil || len(stops) != 1 || stops[0].Name != "NEW" {
		t.Fatalf("stops=%+v err=%v", stops, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "stops_100.json")); !strings.Contains(string(b), "NEW") {
		t.Fatalf("성공했는데 캐시가 그대로다: %s", b)
	}
}

// 정상 응답(200)은 캐시에 쓰고 돌려준다.
func TestOKIsCached(t *testing.T) {
	dir := t.TempDir()
	body := `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","stationNm":"A"}]}}`
	stops, err := clientReturning(dir, http.StatusOK, body).StopsByRoute("100")
	if err != nil || len(stops) != 1 {
		t.Fatalf("stops=%+v err=%v", stops, err)
	}
	if !New("", dir).Cached("stops_100.json") {
		t.Error("캐시에 안 썼다")
	}
}
