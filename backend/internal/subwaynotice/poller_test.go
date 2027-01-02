package subwaynotice

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// 열린데이터광장이 주는 모양 그대로다. 올린 시각은 시간대 표기가 없는 한국 시각이고, 시작과 끝 시각은 UTC 다.
const notices = `{"response":{"header":{"resultCode":"00","resultMsg":"NORMAL SERVICE"},"body":{"items":{"item":[
{"noftTtl":"8호선 장자호수공원역 무정차 통과","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:40:00","lineNmLst":"8호선","xcseSitnBgngDt":null,"xcseSitnEndDt":null},
{"noftTtl":"4호선 혜화역 무정차 통과 종료","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:31:46","lineNmLst":"4호선","xcseSitnBgngDt":null,"xcseSitnEndDt":"2027-01-04T00:31:00.000+00:00"},
{"noftTtl":"6호선 안암역 양방향 무정차 통과 중룟","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:20:12","lineNmLst":"6호선","xcseSitnBgngDt":null,"xcseSitnEndDt":"2027-01-04T00:18:00.000+00:00"},
{"noftTtl":"6호선 안암역 무정차 통과","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:00:00","lineNmLst":"6호선","xcseSitnBgngDt":null,"xcseSitnEndDt":null},
{"noftTtl":"1호선, 4호선 시위 사전 안내","noftSeCd":"6","noftOcrnDt":"2027-01-04T06:00:00","lineNmLst":"1호선, 4호선","xcseSitnBgngDt":"2027-01-03T23:00:00.000+00:00","xcseSitnEndDt":null},
{"noftTtl":"1호선, 4호선 시위 사전 안내","noftSeCd":"6","noftOcrnDt":"2027-01-03T18:10:00","lineNmLst":"1호선, 4호선","xcseSitnBgngDt":"2027-01-03T23:00:00.000+00:00","xcseSitnEndDt":null},
{"noftTtl":"1호선 열차시간표 업데이트","noftSeCd":"7","noftOcrnDt":"2027-01-04T09:00:00","lineNmLst":"1호선","xcseSitnBgngDt":null,"xcseSitnEndDt":null},
{"noftTtl":"연장운행계획 알림","noftSeCd":"8","noftOcrnDt":"2027-01-03T20:15:42","lineNmLst":"3호선,2호선","xcseSitnBgngDt":"2027-01-03T19:00:00.000+00:00","xcseSitnEndDt":"2027-01-04T18:00:00.000+00:00"},
{"noftTtl":"7호선 10시부터 운행 재개 예정","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:10:00","lineNmLst":"7호선","xcseSitnBgngDt":null,"xcseSitnEndDt":null},
{"noftTtl":"7호선 운행 중단","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:00:00","lineNmLst":"7호선","xcseSitnBgngDt":null,"xcseSitnEndDt":null},
{"noftTtl":"9호선 승강설비 정상 복구","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:30:00","lineNmLst":"9호선","xcseSitnBgngDt":null,"xcseSitnEndDt":null},
{"noftTtl":"9호선 승강설비 가동불가","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:00:00","lineNmLst":"9호선","xcseSitnBgngDt":null,"xcseSitnEndDt":null},
{"noftTtl":"고객센터 안내","noftSeCd":"6","noftOcrnDt":"2027-01-04T09:00:00","lineNmLst":null,"xcseSitnBgngDt":null,"xcseSitnEndDt":null}
]}}}}`

func TestActivePicksOngoingNoticesOfTheLine(t *testing.T) {
	now := at(t, "2027-01-04T09:45:00+09:00")
	poller := newPolled(t, &now, notices)
	for _, test := range []struct {
		name, line, from, to string
		want                 []string
	}{
		{"no_end_notice_shown", "8호선", "10:00", "10:20", []string{"8호선 장자호수공원역 무정차 통과"}},
		{"boarding_3h_after_posting_hidden", "8호선", "12:41", "13:00", nil},
		{"started_before_end_notice_hidden", "4호선", "09:50", "10:10", nil},
		{"posted_after_end_time_counts_as_ended", "6호선", "09:50", "10:10", nil},
		{"restored_title_counts_as_ended", "9호선", "09:50", "10:10", nil},
		{"planned_resume_counts_as_ongoing", "7호선", "09:50", "10:10",
			[]string{"7호선 10시부터 운행 재개 예정", "7호선 운행 중단"}},
		{"planned_notice_counted_from_start_and_shown_once", "1호선", "10:50", "11:10",
			[]string{"1호선, 4호선 시위 사전 안내"}},
		{"alighting_before_planned_start_hidden", "1호선", "07:00", "07:50", nil},
		{"shown_until_end_time", "2호선", "23:00", "23:30", []string{"연장운행계획 알림"}},
		{"line_without_notice_empty", "5호선", "09:50", "10:10", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			var titles []string
			for _, notice := range poller.Active(test.line, at(t, "2027-01-04T"+test.from+":00+09:00"),
				at(t, "2027-01-04T"+test.to+":00+09:00")) {
				titles = append(titles, notice.Title)
			}
			if !slices.Equal(titles, test.want) {
				t.Errorf("got %q, want %q", titles, test.want)
			}
		})
	}
}

func TestActiveStopsWhenPollingKeepsFailing(t *testing.T) {
	now := at(t, "2027-01-04T09:45:00+09:00")
	poller := newPolled(t, &now, notices)
	from, to := now, now.Add(time.Hour)
	now = now.Add(maxAge)
	if got := poller.Active("8호선", from, to); len(got) != 1 {
		t.Fatalf("maxAge 안에서는 보여야 한다: %v", got)
	}
	now = now.Add(time.Second)
	if got := poller.Active("8호선", from, to); len(got) != 0 {
		t.Errorf("오래 받지 못했는데 보인다: %v", got)
	}
}

func TestPollErrorHidesKey(t *testing.T) {
	poller := NewPoller("secretkey", slog.New(slog.DiscardHandler))
	poller.BaseURL = "http://127.0.0.1:1"
	err := poller.poll(context.Background())
	if err == nil || strings.Contains(err.Error(), "secretkey") {
		t.Errorf("오류에 키가 있거나 오류가 없다: %v", err)
	}
}

func TestPollRejectsErrorReply(t *testing.T) {
	now := at(t, "2027-01-04T09:45:00+09:00")
	poller := newPolled(t, &now, notices)
	poller.BaseURL = serve(t, `<RESULT><CODE>INFO-100</CODE><MESSAGE><![CDATA[인증키가 유효하지 않습니다.]]></MESSAGE></RESULT>`)
	if err := poller.poll(context.Background()); err == nil || !strings.Contains(err.Error(), "INFO-100") {
		t.Errorf("오류 응답을 알리지 않는다: %v", err)
	}
	if got := poller.Active("8호선", now, now.Add(time.Hour)); len(got) != 1 {
		t.Errorf("한 번 실패했다고 받아 둔 공지를 잃었다: %v", got)
	}
}

func newPolled(t *testing.T, now *time.Time, body string) *Poller {
	t.Helper()
	poller := NewPoller("testkey", slog.New(slog.DiscardHandler))
	poller.BaseURL = serve(t, body)
	poller.Now = func() time.Time { return *now }
	if err := poller.poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	return poller
}

func serve(t *testing.T, body string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func at(t *testing.T, timestamp string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
