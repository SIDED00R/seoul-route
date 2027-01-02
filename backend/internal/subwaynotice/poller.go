// Package subwaynotice 는 서울교통공사가 올리는 지하철 알림(지연, 무정차 통과, 운행 중단 등)을 받아 노선별로 지금 볼 것을 고른다.
package subwaynotice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	pollInterval = time.Minute
	// rowsPerPoll 은 새 것부터 받는 알림 수다. 며칠 전에 올린 예정 공지까지 들어오게 넉넉히 잡았다.
	rowsPerPoll = 30
	// maxAge 보다 오래 받지 못했으면 공지를 내지 않는다. 이미 끝난 지연을 계속 보여 주지 않으려는 것이다.
	maxAge = 10 * time.Minute
	// showFor 는 끝 시각이 없는 공지를 시작 뒤 보여 주는 시간이다. 끝 공지는 대부분 이 안에 나온다.
	showFor = 3 * time.Hour
	// timetableCode 는 정규 시간표 변경 공지다. 받아 둔 시간표에 들어가므로 뺀다.
	timetableCode = "7"
	// 키가 URL 경로에 들어가므로 요청 URL 은 기록하지 않는다.
	defaultBaseURL = "http://openapi.seoul.go.kr:8088"
	// postedLayout 은 알림을 올린 시각의 형식이다. 시간대 표기가 없는 한국 시각이다(실측).
	postedLayout = "2006-01-02T15:04:05"
)

// endedTitle 은 앞선 공지의 상황이 끝났다고 알리는 제목이다.
var endedTitle = regexp.MustCompile(`종료|정상\s*(운행|운영|통과|화|복구)|재개|완료|해제|타결`)

// ongoingTitle 은 endedTitle 의 말이 있어도 아직 끝나지 않은 공지의 제목이다("운행 재개 예정").
var ongoingTitle = regexp.MustCompile(`예정|까지|비정상`)

var errorCode = regexp.MustCompile(`^\s*<RESULT><CODE>([^<]+)</CODE>`)

var seoulTime = time.FixedZone("KST", 9*60*60)

// Notice 는 경로에 붙이는 공지 하나다.
type Notice struct {
	Title string    `json:"title"`
	At    time.Time `json:"at"` // 올린 시각
}

// entry 는 받은 알림 하나다. ended 면 앞선 상황이 끝났다는 알림이다.
type entry struct {
	Notice
	lines  []string
	ended  bool
	starts time.Time
	until  time.Time
}

// Poller 는 알림을 주기적으로 받아 메모리에 둔다.
type Poller struct {
	BaseURL   string
	Now       func() time.Time // 테스트에서만 바꾼다
	key       string
	http      *http.Client
	log       *slog.Logger
	mutex     sync.RWMutex
	entries   []entry // 새 것부터
	fetchedAt time.Time
}

func NewPoller(key string, log *slog.Logger) *Poller {
	return &Poller{BaseURL: defaultBaseURL, key: key, http: &http.Client{Timeout: 20 * time.Second}, log: log,
		Now: time.Now}
}

// Run 은 즉시 한 번 받은 뒤 pollInterval 마다 반복한다. ctx 취소로 끝난다.
func (p *Poller) Run(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if err := p.poll(ctx); err != nil {
			p.log.Warn("subway notice poll failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Active 는 line 을 from 부터 to 까지 타는 동안 볼 공지를 새 것부터 돌려준다. 같은 제목은 하나만 준다.
func (p *Poller) Active(line string, from, to time.Time) []Notice {
	p.mutex.RLock()
	defer p.mutex.RUnlock()
	if p.Now().Sub(p.fetchedAt) > maxAge {
		return nil
	}
	var notices []Notice
	var endedAt time.Time // 이때까지 시작한 상황은 끝났다
	for _, entry := range p.entries {
		if !slices.Contains(entry.lines, line) {
			continue
		}
		if entry.ended {
			if endedAt.IsZero() {
				endedAt = entry.At
			}
			continue
		}
		overlaps := entry.starts.Before(to) && entry.until.After(from)
		shown := slices.ContainsFunc(notices, func(notice Notice) bool { return notice.Title == entry.Title })
		if overlaps && !shown && entry.starts.After(endedAt) {
			notices = append(notices, entry.Notice)
		}
	}
	return notices
}

func (p *Poller) poll(ctx context.Context) error {
	rows, err := p.fetch(ctx)
	if err != nil {
		return err
	}
	var entries []entry
	for _, row := range rows {
		if parsed, ok := row.parse(); ok {
			entries = append(entries, parsed)
		}
	}
	if len(entries) == 0 {
		return errors.New("읽은 알림 0건")
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return b.At.Compare(a.At) })
	p.mutex.Lock()
	p.entries, p.fetchedAt = entries, p.Now()
	p.mutex.Unlock()
	return nil
}

type row struct {
	Title  string     `json:"noftTtl"`
	Code   string     `json:"noftSeCd"`
	Posted string     `json:"noftOcrnDt"`
	Lines  string     `json:"lineNmLst"` // "1호선, 4호선"
	Begins *time.Time `json:"xcseSitnBgngDt"`
	Ends   *time.Time `json:"xcseSitnEndDt"`
}

// parse 는 노선이 없거나 시간표 변경인 알림이면 false 다.
func (r row) parse() (entry, bool) {
	posted, err := time.ParseInLocation(postedLayout, r.Posted, seoulTime)
	lines := strings.FieldsFunc(r.Lines, func(c rune) bool { return c == ',' || c == ' ' })
	if err != nil || len(lines) == 0 || r.Code == timetableCode {
		return entry{}, false
	}
	parsed := entry{Notice: Notice{Title: strings.TrimSpace(r.Title), At: posted}, lines: lines, starts: posted}
	if r.Begins != nil && r.Begins.After(posted) {
		parsed.starts = *r.Begins
	}
	parsed.until = parsed.starts.Add(showFor)
	if r.Ends != nil {
		parsed.until = *r.Ends
	}
	// 끝난 시각이 지나서 올린 알림은 제목에 끝났다는 말이 없어도 끝났다는 알림이다.
	parsed.ended = endedTitle.MatchString(r.Title) && !ongoingTitle.MatchString(r.Title) || !parsed.until.After(posted)
	return parsed, true
}

type response struct {
	Response struct {
		Header struct {
			Code    string `json:"resultCode"`
			Message string `json:"resultMsg"`
		} `json:"header"`
		Body struct {
			Items struct {
				Item []row `json:"item"`
			} `json:"items"`
		} `json:"body"`
	} `json:"response"`
}

func (p *Poller) fetch(ctx context.Context) ([]row, error) {
	url := fmt.Sprintf("%s/%s/json/getNtceList/1/%d/", p.BaseURL, p.key, rowsPerPoll)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("요청 생성 실패")
	}
	reply, err := p.http.Do(request)
	if err != nil {
		// *url.Error 는 키가 든 URL 을 포함하므로 원인만 남긴다.
		if cause := errors.Unwrap(err); cause != nil {
			err = cause
		}
		return nil, err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", reply.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(reply.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("응답 읽기 실패: %w", err)
	}
	// 키가 잘못되면 상태 코드 200 에 XML 로 답한다(실측).
	if code := errorCode.FindSubmatch(content); code != nil {
		return nil, fmt.Errorf("API %s", code[1])
	}
	var body response
	if err := json.Unmarshal(content, &body); err != nil {
		return nil, fmt.Errorf("응답 해석 실패: %w", err)
	}
	if header := body.Response.Header; header.Code != "00" {
		return nil, fmt.Errorf("API %s %s", header.Code, header.Message)
	}
	return body.Response.Body.Items.Item, nil
}
