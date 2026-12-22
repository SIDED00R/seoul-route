package gbfs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 가짜 열린데이터광장: 1페이지 1000행, 2페이지 3행 → 짧은 페이지에서 멈춰야 한다. list_total_count 는 일부러 엉뚱한 값.
func fakeUpstream(t *testing.T, fail *bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *fail {
			w.WriteHeader(500)
			return
		}
		var start, end int
		fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/testkey/json/bikeList/"), "%d/%d/", &start, &end)
		count := 1000
		if start > 1000 {
			count = 3
		}
		rows := make([]map[string]string, 0, count)
		for i := 0; i < count; i++ {
			id := start + i
			rows = append(rows, map[string]string{"stationId": fmt.Sprintf("ST-%d", id), "stationName": "s",
				"stationLatitude": "37.55", "stationLongitude": "126.97", "rackTotCnt": "10",
				"parkingBikeTotCnt": fmt.Sprintf("%d", id%12)})
		}
		json.NewEncoder(w).Encode(map[string]any{"rentBikeStatus": map[string]any{
			"list_total_count": 5, "RESULT": map[string]string{"CODE": "INFO-000"}, "row": rows}})
	}))
}

// pollLog 는 Poller 가 수집 한 번을 끝낼 때마다 남기는 로그(성공·실패 한 줄)를 신호로 바꾸는 로그 핸들러다.
type pollLog chan struct{}

func (l pollLog) Enabled(context.Context, slog.Level) bool { return true }

func (l pollLog) Handle(context.Context, slog.Record) error {
	l <- struct{}{}
	return nil
}

func (l pollLog) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l pollLog) WithGroup(string) slog.Handler { return l }

// newTestPoller 는 upstream 을 보는 Poller 와, Run 을 띄워 수집을 한 번 끝내고 멈추는 함수다. 시각은 *now 를 따른다.
func newTestPoller(upstream *httptest.Server, now *time.Time) (*Poller, func()) {
	polled := make(pollLog)
	poller := NewPoller("testkey", slog.New(polled))
	poller.BaseURL = upstream.URL
	poller.Now = func() time.Time { return *now }
	return poller, func() {
		ctx, cancel := context.WithCancel(context.Background())
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			poller.Run(ctx)
		}()
		<-polled
		cancel()
		<-stopped
	}
}

// polledPoller 는 fakeUpstream 을 한 번 수집한 Poller 다. 시각은 *now 를 따른다.
func polledPoller(upstream *httptest.Server, now *time.Time) *Poller {
	poller, poll := newTestPoller(upstream, now)
	poll()
	return poller
}

type stationStatus struct {
	ID    string `json:"station_id"`
	Bikes int    `json:"num_bikes_available"`
	Docks int    `json:"num_docks_available"`
	Rent  bool   `json:"is_renting"`
}

// stationStatuses 는 station_status.json 응답의 대여소 목록이다.
func stationStatuses(t *testing.T, handler *Handler) (*httptest.ResponseRecorder, []stationStatus) {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/gbfs/station_status.json", nil))
	var out struct {
		Data struct {
			Stations []stationStatus `json:"stations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatalf("status=%d body=%s: %v", recorder.Code, recorder.Body.String(), err)
	}
	return recorder, out.Data.Stations
}

func TestPoller(t *testing.T) {
	t.Run("short_page_ends_paging_with_all_stations", checkPollerShortPageEndsPagingWithAllStations)
	t.Run("info_200_after_exact_multiple_keeps_collected_stations",
		checkPollerInformation200AfterExactMultipleKeepsCollectedStations)
	t.Run("upstream_failure_keeps_last_snapshot_fresh", checkPollerUpstreamFailureKeepsLastSnapshotFresh)
	t.Run("snapshot_older_than_max_age_stale", checkPollerSnapshotOlderThanMaxAgeStale)
}

func checkPollerShortPageEndsPagingWithAllStations(t *testing.T) {
	fail := false
	upstream := fakeUpstream(t, &fail)
	defer upstream.Close()
	now := time.Now()
	snapshot, stale := polledPoller(upstream, &now).Current()
	if snapshot == nil || stale || len(snapshot.Stations) != 1003 {
		t.Fatalf("snapshot=%v stale=%v, want 1003 fresh stations", snapshot, stale)
	}
}

// 총수가 정확히 pageSize 의 배수면 마지막 페이지가 꽉 차고 다음 요청은 평면 INFO-200(실측 본문)이다 → 빈 페이지로 끝나야 한다.
func checkPollerInformation200AfterExactMultipleKeepsCollectedStations(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int
		fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/testkey/json/bikeList/"), "%d/%d/", &start, &end)
		if start > 2000 {
			w.Write([]byte(`{"CODE":"INFO-200","MESSAGE":"해당하는 데이터가 없습니다."}`))
			return
		}
		rows := make([]map[string]string, 0, 1000)
		for id := start; id <= end && id <= 2000; id++ {
			rows = append(rows, map[string]string{"stationId": fmt.Sprintf("ST-%d", id), "stationName": "s",
				"stationLatitude": "37.55", "stationLongitude": "126.97", "rackTotCnt": "10", "parkingBikeTotCnt": "1"})
		}
		json.NewEncoder(w).Encode(map[string]any{"rentBikeStatus": map[string]any{
			"list_total_count": len(rows), "RESULT": map[string]string{"CODE": "INFO-000"}, "row": rows}})
	}))
	defer upstream.Close()
	now := time.Now()
	// INFO-200 을 오류로 보면 수집분 전량이 버려진다.
	if snapshot, _ := polledPoller(upstream, &now).Current(); snapshot == nil || len(snapshot.Stations) != 2000 {
		t.Fatalf("snapshot=%v, want 2000 stations", snapshot)
	}
}

func checkPollerUpstreamFailureKeepsLastSnapshotFresh(t *testing.T) {
	fail := false
	upstream := fakeUpstream(t, &fail)
	defer upstream.Close()
	now := time.Now()
	poller, poll := newTestPoller(upstream, &now)
	poll()
	fail = true
	poll()
	if snapshot, stale := poller.Current(); snapshot == nil || stale {
		t.Fatalf("snapshot=%v stale=%v, want last snapshot not stale", snapshot, stale)
	}
}

func checkPollerSnapshotOlderThanMaxAgeStale(t *testing.T) {
	fail := false
	upstream := fakeUpstream(t, &fail)
	defer upstream.Close()
	now := time.Now()
	poller := polledPoller(upstream, &now)
	now = now.Add(10*time.Minute + time.Second)
	if _, stale := poller.Current(); !stale {
		t.Fatal("stale=false, want true")
	}
}

func TestHandler(t *testing.T) {
	fail := false
	upstream := fakeUpstream(t, &fail)
	defer upstream.Close()

	// ST-1: 1대 → docks 9. ST-11: 11대 → docks 0(10-11 → 음수는 0)
	t.Run("station_status_maps_bikes_and_clamps_docks", func(t *testing.T) {
		now := time.Now()
		recorder, stations := stationStatuses(t, &Handler{Poller: polledPoller(upstream, &now), BaseURL: "http://api/gbfs"})
		if recorder.Code != 200 || len(stations) != 1003 {
			t.Fatalf("status=%d stations=%d, want 200 and 1003", recorder.Code, len(stations))
		}
		if want := (stationStatus{ID: "ST-1", Bikes: 1, Docks: 9, Rent: true}); stations[0] != want {
			t.Errorf("stations[0]=%+v, want %+v", stations[0], want)
		}
		if want := (stationStatus{ID: "ST-11", Bikes: 11, Docks: 0, Rent: true}); stations[10] != want {
			t.Errorf("stations[10]=%+v, want %+v", stations[10], want)
		}
	})

	t.Run("gbfs_json_lists_station_status_feed_url", func(t *testing.T) {
		now := time.Now()
		handler := &Handler{Poller: polledPoller(upstream, &now), BaseURL: "http://api/gbfs"}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/gbfs/gbfs.json", nil))
		if !strings.Contains(recorder.Body.String(), `"http://api/gbfs/station_status.json"`) {
			t.Fatalf("gbfs.json = %s, want station_status feed url", recorder.Body.String())
		}
	})

	t.Run("stale_snapshot_stops_renting", func(t *testing.T) {
		now := time.Now()
		handler := &Handler{Poller: polledPoller(upstream, &now), BaseURL: "http://api/gbfs"}
		now = now.Add(10*time.Minute + time.Second)
		recorder, stations := stationStatuses(t, handler)
		if recorder.Header().Get("X-GBFS-Stale") != "true" || stations[0].Rent {
			t.Fatalf("X-GBFS-Stale=%q stations[0]=%+v, want true and not renting", recorder.Header().Get("X-GBFS-Stale"),
				stations[0])
		}
	})
}
