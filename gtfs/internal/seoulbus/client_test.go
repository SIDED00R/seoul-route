package seoulbus

import (
	"errors"
	"io"
	"net/http"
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
