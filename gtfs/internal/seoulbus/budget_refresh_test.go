package seoulbus_test

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

const (
	oldBody = `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","no":"1","stationNm":"OLD"}]}}`
	newBody = `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","no":"1","stationNm":"NEW"}]}}`
)

// failedLines 는 deploy/refresh/checks.py 가 세는 끝까지 실패한 조회 줄 패턴이다.
var failedLines = regexp.MustCompile(`(?m)^.*\(\d+\)( 경로)?: .*$`)

type fakeBusAPI struct {
	calls map[string]int // 조회 이름 → 호출 수
	fail  map[string]int // "operation/노선" → 앞으로 401 을 낼 횟수(-1 이면 계속)
	// listFail 은 앞으로 노선 목록 조회에 낼 실패 상태 코드들이다.
	listFail []int
}

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func (f *fakeBusAPI) RoundTrip(r *http.Request) (*http.Response, error) {
	operation := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.calls[operation]++
	query := r.URL.Query()
	body := `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[]}}`
	switch operation {
	case "getBusRouteList":
		if len(f.listFail) > 0 {
			status := f.listFail[0]
			f.listFail = f.listFail[1:]
			return reply(status, "실패"), nil
		}
		if query.Get("strSrch") == "1" {
			body = `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[` +
				`{"busRouteId":"101","busRouteNm":"A"},{"busRouteId":"102","busRouteNm":"B"},` +
				`{"busRouteId":"103","busRouteNm":"C"},{"busRouteId":"104","busRouteNm":"D"}]}}`
		}
	case "getStaionByRoute", "getRoutePath":
		key := operation + "/" + query.Get("busRouteId")
		if count := f.fail[key]; count != 0 {
			f.fail[key] = count - 1
			return reply(401, `{"status":401}`), nil
		}
		body = newBody
	}
	return reply(200, body), nil
}

// 오래된 캐시 파일을 시각과 함께 만든다.
func writeOld(t *testing.T, directory, name string, at time.Time) {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(oldBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// refreshWithinBudget 은 directory 캐시를 api 대역으로 budget 만큼 다시 받고 진행 출력을 돌려준다.
func refreshWithinBudget(t *testing.T, directory string, api *fakeBusAPI, budget int) string {
	t.Helper()
	client := seoulbus.New("k", directory)
	client.MinGap, client.RetryGap = 0, 0
	client.HTTP = &http.Client{Transport: api}
	var out bytes.Buffer
	if err := seoulbus.RefreshWithinBudget(client, budget, &out); err != nil {
		t.Fatalf("err=%v\n%s", err, out.String())
	}
	return out.String()
}

// readCache 는 캐시 파일 내용이다. 없으면 빈 문자열.
func readCache(directory, name string) string {
	data, _ := os.ReadFile(filepath.Join(directory, name))
	return string(data)
}

func TestRefreshWithinBudget(t *testing.T) {
	base := time.Now().Add(-30 * 24 * time.Hour)
	// 한도가 노선 수보다 작으면 새 노선 → 오래 받은 노선 순으로 기능마다 한도만큼만 부르고, 나머지는 이전 파일 그대로다.
	t.Run("budget_below_route_count_refreshes_new_then_oldest", func(t *testing.T) {
		checkRefreshBelowRouteCountNewThenOldest(t, base)
	})
	// 한도가 노선 수와 같을 때(운영처럼 다 받을 수 없을 때): 첫 패스가 실패 수만큼 남겨 두고 멈춰 그 몫으로 다시 받는다.
	t.Run("first_pass_failure_retried_within_reserved_budget", func(t *testing.T) {
		checkRefreshFirstPassFailureRetried(t, base)
	})
	// 맨 뒤 노선의 마지막 호출이 실패하면 남은 몫이 없어 다시 받지 않고 한도를 넘지 않는다.
	t.Run("last_call_failure_not_retried_over_budget", func(t *testing.T) {
		checkRefreshLastCallFailureNotRetried(t, base)
	})
	// 실패한 노선은 남은 건수 안에서 한 번 더 받는다. 두 번 다 실패한 노선만 갱신 스크립트가 세는 줄로 남고 이전 파일을 쓴다.
	t.Run("budget_above_route_count_retries_failures_once", func(t *testing.T) {
		checkRefreshAboveRouteCountRetriesFailuresOnce(t, base)
	})
	// 노선 목록은 한 건만 못 받아도 갱신 전체가 멈추므로 5xx 와 429 면 다시 받는다.
	t.Run("route_list_retried_after_temporary_failures", func(t *testing.T) {
		api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{}, listFail: []int{503, 429}}
		refreshWithinBudget(t, t.TempDir(), api, 4)
		wantCalls := map[string]int{"getBusRouteList": 12, "getStaionByRoute": 4, "getRoutePath": 4}
		if !reflect.DeepEqual(api.calls, wantCalls) {
			t.Errorf("calls = %v, want %v", api.calls, wantCalls)
		}
	})
	t.Run("route_list_not_retried_after_unauthorized", func(t *testing.T) {
		api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{}, listFail: []int{401}}
		client := seoulbus.New("k", t.TempDir())
		client.MinGap, client.RetryGap = 0, 0
		client.HTTP = &http.Client{Transport: api}
		err := seoulbus.RefreshWithinBudget(client, 4, io.Discard)
		if wantCalls := map[string]int{"getBusRouteList": 1}; err == nil || !reflect.DeepEqual(api.calls, wantCalls) {
			t.Errorf("err = %v, calls = %v, want HTTP 401 error, %v", err, api.calls, wantCalls)
		}
	})
}

func checkRefreshBelowRouteCountNewThenOldest(t *testing.T, base time.Time) {
	directory := t.TempDir()
	writeOld(t, directory, "stops_101.json", base.Add(2*time.Hour))
	writeOld(t, directory, "stops_102.json", base.Add(3*time.Hour))
	writeOld(t, directory, "stops_103.json", base.Add(1*time.Hour))
	writeOld(t, directory, "path_101.json", base.Add(2*time.Hour))
	writeOld(t, directory, "path_102.json", base.Add(3*time.Hour))
	writeOld(t, directory, "path_103.json", base.Add(1*time.Hour))
	api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{}}
	out := refreshWithinBudget(t, directory, api, 2)
	wantCalls := map[string]int{"getBusRouteList": 10, "getStaionByRoute": 2, "getRoutePath": 2}
	if !reflect.DeepEqual(api.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", api.calls, wantCalls)
	}
	// 104 는 새 노선, 103 이 가장 오래됐다. 101·102 는 다음 실행 몫
	got := []string{readCache(directory, "stops_101.json"), readCache(directory, "stops_102.json"),
		readCache(directory, "stops_103.json"), readCache(directory, "stops_104.json"),
		readCache(directory, "path_101.json"), readCache(directory, "path_102.json"),
		readCache(directory, "path_103.json"), readCache(directory, "path_104.json")}
	wantBodies := []string{oldBody, oldBody, newBody, newBody, oldBody, oldBody, newBody, newBody}
	if !reflect.DeepEqual(got, wantBodies) {
		t.Errorf("stops_101..104, path_101..104 = %q, want %q", got, wantBodies)
	}
	if lines := failedLines.FindAllString(out, -1); lines != nil {
		t.Errorf("failed lines = %q, want none", lines)
	}
}

func checkRefreshFirstPassFailureRetried(t *testing.T, base time.Time) {
	directory := writeFourOld(t, base)
	api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{"getStaionByRoute/101": 1}}
	out := refreshWithinBudget(t, directory, api, 4)
	wantCalls := map[string]int{"getBusRouteList": 10, "getStaionByRoute": 4, "getRoutePath": 4}
	if !reflect.DeepEqual(api.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", api.calls, wantCalls)
	}
	got := []string{readCache(directory, "stops_101.json"), readCache(directory, "stops_102.json"),
		readCache(directory, "stops_103.json"), readCache(directory, "stops_104.json")}
	if want := []string{newBody, newBody, newBody, oldBody}; !reflect.DeepEqual(got, want) {
		t.Errorf("stops_101..104 = %q, want %q", got, want)
	}
	if lines := failedLines.FindAllString(out, -1); lines != nil {
		t.Errorf("failed lines = %q, want none", lines)
	}
}

func checkRefreshLastCallFailureNotRetried(t *testing.T, base time.Time) {
	directory := writeFourOld(t, base)
	api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{"getStaionByRoute/104": 1}}
	out := refreshWithinBudget(t, directory, api, 4)
	wantCalls := map[string]int{"getBusRouteList": 10, "getStaionByRoute": 4, "getRoutePath": 4}
	if !reflect.DeepEqual(api.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", api.calls, wantCalls)
	}
	got := []string{readCache(directory, "stops_101.json"), readCache(directory, "stops_102.json"),
		readCache(directory, "stops_103.json"), readCache(directory, "stops_104.json")}
	if want := []string{newBody, newBody, newBody, oldBody}; !reflect.DeepEqual(got, want) {
		t.Errorf("stops_101..104 = %q, want %q", got, want)
	}
	want := []string{`  D(104): getStaionByRoute: HTTP 401 {"status":401}`}
	if lines := failedLines.FindAllString(out, -1); !reflect.DeepEqual(lines, want) {
		t.Errorf("failed lines = %q, want %q", lines, want)
	}
}

func checkRefreshAboveRouteCountRetriesFailuresOnce(t *testing.T, base time.Time) {
	directory := t.TempDir()
	writeOld(t, directory, "stops_103.json", base)
	api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{
		"getStaionByRoute/101": 1,  // 한 번 실패 후 성공
		"getStaionByRoute/103": -1, // 계속 실패
		"getRoutePath/102":     -1,
	}}
	out := refreshWithinBudget(t, directory, api, 10)
	// 4 + 다시 2, 4 + 다시 1
	wantCalls := map[string]int{"getBusRouteList": 10, "getStaionByRoute": 6, "getRoutePath": 5}
	if !reflect.DeepEqual(api.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", api.calls, wantCalls)
	}
	got := []string{readCache(directory, "stops_101.json"), readCache(directory, "stops_103.json")}
	if want := []string{newBody, oldBody}; !reflect.DeepEqual(got, want) {
		t.Errorf("stops_101, stops_103 = %q, want %q", got, want)
	}
	want := []string{
		`  C(103): getStaionByRoute: HTTP 401 {"status":401}`,
		`  B(102) 경로: getRoutePath: HTTP 401 {"status":401}`,
	}
	if lines := failedLines.FindAllString(out, -1); !reflect.DeepEqual(lines, want) {
		t.Errorf("failed lines = %q, want %q", lines, want)
	}
}

// writeFourOld 는 노선 101~104 의 정류장·경로 캐시를 101 이 가장 오래되게 만든다.
func writeFourOld(t *testing.T, base time.Time) string {
	t.Helper()
	directory := t.TempDir()
	writeOld(t, directory, "stops_101.json", base)
	writeOld(t, directory, "stops_102.json", base.Add(1*time.Hour))
	writeOld(t, directory, "stops_103.json", base.Add(2*time.Hour))
	writeOld(t, directory, "stops_104.json", base.Add(3*time.Hour))
	writeOld(t, directory, "path_101.json", base)
	writeOld(t, directory, "path_102.json", base.Add(1*time.Hour))
	writeOld(t, directory, "path_103.json", base.Add(2*time.Hour))
	writeOld(t, directory, "path_104.json", base.Add(3*time.Hour))
	return directory
}
