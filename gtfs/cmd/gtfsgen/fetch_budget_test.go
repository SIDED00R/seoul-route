package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

type fakeBusAPI struct {
	calls map[string]int // 조회 이름 → 호출 수
	fail  map[string]int // "op/노선" → 앞으로 401 을 낼 횟수(-1 이면 계속)
}

const oldBody = `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[{"seq":"1","no":"1","stationNm":"OLD"}]}}`

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func (f *fakeBusAPI) RoundTrip(r *http.Request) (*http.Response, error) {
	op := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.calls[op]++
	q := r.URL.Query()
	body := `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[]}}`
	switch op {
	case "getBusRouteList":
		if q.Get("strSrch") == "1" {
			body = `{"msgHeader":{"headerCd":"0"},"msgBody":{"itemList":[` +
				`{"busRouteId":"101","busRouteNm":"A"},{"busRouteId":"102","busRouteNm":"B"},` +
				`{"busRouteId":"103","busRouteNm":"C"},{"busRouteId":"104","busRouteNm":"D"}]}}`
		}
	case "getStaionByRoute", "getRoutePath":
		key := op + "/" + q.Get("busRouteId")
		if n := f.fail[key]; n != 0 {
			f.fail[key] = n - 1
			return reply(401, `{"status":401}`), nil
		}
		body = strings.Replace(oldBody, "OLD", "NEW", 1)
	}
	return reply(200, body), nil
}

// 오래된 캐시 파일을 시각과 함께 만든다.
func writeOld(t *testing.T, dir, name string, at time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(oldBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

func runFetchBudget(t *testing.T, dir string, api *fakeBusAPI, budget int) string {
	t.Helper()
	c := seoulbus.New("k", dir)
	c.MinGap = 0
	c.HTTP = &http.Client{Transport: api}
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	err := fetchBudget(c, budget)
	w.Close()
	os.Stdout = stdout
	out, _ := io.ReadAll(r)
	if err != nil {
		t.Fatalf("err=%v\n%s", err, out)
	}
	return string(out)
}

// has 는 캐시 파일이 word(OLD·NEW)를 담고 있는지 본다.
func has(dir, name, word string) bool {
	b, err := os.ReadFile(filepath.Join(dir, name))
	return err == nil && strings.Contains(string(b), word)
}

// 한도가 노선 수보다 작으면 새 노선 → 오래 받은 노선 순으로 기능마다 한도만큼만 부르고, 나머지는 이전 파일 그대로다.
func TestFetchBudgetRefreshesOldestWithinBudget(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-30 * 24 * time.Hour)
	for _, prefix := range []string{"stops_", "path_"} {
		writeOld(t, dir, prefix+"101.json", base.Add(2*time.Hour))
		writeOld(t, dir, prefix+"102.json", base.Add(3*time.Hour))
		writeOld(t, dir, prefix+"103.json", base.Add(1*time.Hour))
	}
	api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{}}
	out := runFetchBudget(t, dir, api, 2)
	if api.calls["getStaionByRoute"] != 2 || api.calls["getRoutePath"] != 2 || api.calls["getBusRouteList"] != 10 {
		t.Fatalf("calls=%v", api.calls)
	}
	for _, prefix := range []string{"stops_", "path_"} {
		// 104 는 새 노선, 103 이 가장 오래됐다. 101·102 는 다음 실행 몫
		if !has(dir, prefix+"104.json", "NEW") || !has(dir, prefix+"103.json", "NEW") {
			t.Errorf("%s 104·103 을 받아야", prefix)
		}
		if !has(dir, prefix+"101.json", "OLD") || !has(dir, prefix+"102.json", "OLD") {
			t.Errorf("%s 101·102 는 그대로여야", prefix)
		}
	}
	if !strings.Contains(out, "정류장 2건 조회(새 노선 1개), 실패 0개") {
		t.Errorf("out=%s", out)
	}
}

// 한도가 노선 수와 같을 때(운영처럼 다 받을 수 없을 때): 첫 패스가 실패 수만큼 남겨 두고 멈춰 그 몫으로 다시 받는다.
// 맨 뒤 노선의 마지막 호출이 실패하면 남은 몫이 없어 다시 받지 않는다. 어느 쪽이든 기능마다 한도를 넘지 않는다.
func TestFetchBudgetRetriesWithinBudget(t *testing.T) {
	for _, tc := range []struct {
		failing     string
		refreshed   []string // 이번에 새로 받은 노선
		untouched   []string // 이전 파일 그대로
		failedLines int      // 끝까지 실패한 정류장 줄 수
	}{
		{"101", []string{"101", "102", "103"}, []string{"104"}, 0},
		{"104", []string{"101", "102", "103"}, []string{"104"}, 1},
	} {
		dir := t.TempDir()
		base := time.Now().Add(-30 * 24 * time.Hour)
		for i, id := range []string{"101", "102", "103", "104"} { // 101 이 가장 오래됐다
			writeOld(t, dir, "stops_"+id+".json", base.Add(time.Duration(i)*time.Hour))
			writeOld(t, dir, "path_"+id+".json", base.Add(time.Duration(i)*time.Hour))
		}
		api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{"getStaionByRoute/" + tc.failing: 1}}
		out := runFetchBudget(t, dir, api, 4)
		if api.calls["getStaionByRoute"] != 4 {
			t.Errorf("%s 실패: 정류장 호출 %d, 한도 4", tc.failing, api.calls["getStaionByRoute"])
		}
		for _, id := range tc.refreshed {
			if !has(dir, "stops_"+id+".json", "NEW") {
				t.Errorf("%s 실패: %s 를 받아야", tc.failing, id)
			}
		}
		for _, id := range tc.untouched {
			if !has(dir, "stops_"+id+".json", "OLD") {
				t.Errorf("%s 실패: %s 는 그대로여야", tc.failing, id)
			}
		}
		if n := strings.Count(out, "("+tc.failing+"): getStaionByRoute: HTTP 401"); n != tc.failedLines {
			t.Errorf("%s 실패: 실패 줄 %d개, 기대 %d개\n%s", tc.failing, n, tc.failedLines, out)
		}
	}
}

// 실패한 노선은 남은 건수 안에서 한 번 더 받는다. 두 번 다 실패한 노선만 refresh-data.ps1 이 세는 줄로 남고 이전 파일을 쓴다.
func TestFetchBudgetRetriesFailuresOnce(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-30 * 24 * time.Hour)
	writeOld(t, dir, "stops_103.json", base)
	api := &fakeBusAPI{calls: map[string]int{}, fail: map[string]int{
		"getStaionByRoute/101": 1,  // 한 번 실패 후 성공
		"getStaionByRoute/103": -1, // 계속 실패
		"getRoutePath/102":     -1,
	}}
	out := runFetchBudget(t, dir, api, 10)
	if api.calls["getStaionByRoute"] != 6 || api.calls["getRoutePath"] != 5 { // 4 + 다시 2, 4 + 다시 1
		t.Fatalf("calls=%v", api.calls)
	}
	if !has(dir, "stops_101.json", "NEW") || !has(dir, "stops_103.json", "OLD") {
		t.Errorf("101 은 다시 받아 새것, 103 은 이전 파일이어야")
	}
	var failedLines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "  ") {
			failedLines = append(failedLines, l)
		}
	}
	want := []string{
		`  C(103): getStaionByRoute: HTTP 401 {"status":401}`,
		`  B(102) 경로: getRoutePath: HTTP 401 {"status":401}`,
	}
	if strings.Join(failedLines, "\n") != strings.Join(want, "\n") {
		t.Errorf("실패 줄=%q", failedLines)
	}
}
