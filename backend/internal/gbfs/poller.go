// Package gbfs 는 서울 열린데이터광장 따릉이 bikeList 를 GBFS 2.3 피드로 바꿔 OTP 에 제공한다.
// 폴링 결과는 메모리 스냅샷 하나로 유지한다. 상류가 실패하면 마지막 정상 스냅샷을 계속 내고, maxAge 를 넘기면 stale 로 표시한다.
package gbfs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pageSize     = 1000
	pollInterval = 60 * time.Second
	maxAge       = 10 * time.Minute
	systemID     = "ttareungi"
	// 키가 URL 경로에 들어가므로 요청 URL은 기록하지 않는다.
	defaultBaseURL = "http://openapi.seoul.go.kr:8088"
)

type Station struct {
	ID                  string
	Name                string
	Latitude, Longitude float64
	Capacity            int
	Bikes               int
}

type Snapshot struct {
	Stations  []Station
	FetchedAt time.Time
}

type Poller struct {
	BaseURL string
	// Now 는 수집 시각과 stale 판정에 쓰는 현재 시각이다. NewPoller 는 time.Now 를 넣는다(테스트에서만 바꾼다).
	Now          func() time.Time
	key          string
	http         *http.Client
	log          *slog.Logger
	mutex        sync.RWMutex
	snapshot     *Snapshot
	failureCount int
}

func NewPoller(key string, log *slog.Logger) *Poller {
	return &Poller{BaseURL: defaultBaseURL, key: key, http: &http.Client{Timeout: 30 * time.Second}, log: log,
		Now: time.Now}
}

// Run 은 즉시 1회 수집한 뒤 pollInterval 마다 반복한다. ctx 취소로 끝난다.
func (p *Poller) Run(ctx context.Context) {
	p.pollOnce(ctx)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.pollOnce(ctx)
		}
	}
}

func (p *Poller) pollOnce(ctx context.Context) {
	stations, skipped, err := p.fetchAll(ctx)
	if err != nil {
		p.mutex.Lock()
		p.failureCount++
		failureCount := p.failureCount
		p.mutex.Unlock()
		p.log.Warn("gbfs poll failed", "err", err.Error(), "consecutive", failureCount)
		return
	}
	p.mutex.Lock()
	p.snapshot = &Snapshot{Stations: stations, FetchedAt: p.Now()}
	p.failureCount = 0
	p.mutex.Unlock()
	p.log.Info("gbfs poll ok", "stations", len(stations), "skipped", skipped)
}

// Current 는 마지막 정상 스냅샷과 stale 여부(maxAge 초과 또는 스냅샷 없음)를 돌려준다.
func (p *Poller) Current() (*Snapshot, bool) {
	p.mutex.RLock()
	defer p.mutex.RUnlock()
	if p.snapshot == nil {
		return nil, true
	}
	return p.snapshot, p.Now().Sub(p.snapshot.FetchedAt) > maxAge
}

// fetchAll 은 짧은 페이지가 나올 때까지 모든 페이지를 읽는다. 두 번째 값은 읽지 못해 건너뛴 행 수다.
func (p *Poller) fetchAll(ctx context.Context) ([]Station, int, error) {
	var all []Station
	seen := map[string]bool{}
	skipped := 0
	for page := 1; page <= 10; page++ {
		rows, err := p.fetchPage(ctx, (page-1)*pageSize+1, page*pageSize)
		if err != nil {
			return nil, 0, fmt.Errorf("page %d: %w", page, err)
		}
		for _, row := range rows {
			station, err := row.station()
			if err != nil {
				skipped++
				continue
			}
			if seen[station.ID] {
				continue
			}
			seen[station.ID] = true
			all = append(all, station)
		}
		if len(rows) < pageSize {
			break
		}
	}
	if len(all) == 0 {
		return nil, 0, errors.New("대여소 0건")
	}
	return all, skipped, nil
}

type row struct {
	StationID string `json:"stationId"`
	Name      string `json:"stationName"`
	Latitude  string `json:"stationLatitude"`
	Longitude string `json:"stationLongitude"`
	Rack      string `json:"rackTotCnt"`
	Bikes     string `json:"parkingBikeTotCnt"`
}

func (r row) station() (Station, error) {
	latitude, errLatitude := strconv.ParseFloat(strings.TrimSpace(r.Latitude), 64)
	longitude, errLongitude := strconv.ParseFloat(strings.TrimSpace(r.Longitude), 64)
	rack, errRack := strconv.Atoi(strings.TrimSpace(r.Rack))
	bikes, errBikes := strconv.Atoi(strings.TrimSpace(r.Bikes))
	if errLatitude != nil || errLongitude != nil || errRack != nil || errBikes != nil ||
		r.StationID == "" || latitude == 0 || longitude == 0 {
		return Station{}, errors.New("행 파싱 실패")
	}
	return Station{
		ID:        r.StationID,
		Name:      r.Name,
		Latitude:  latitude,
		Longitude: longitude,
		Capacity:  rack,
		Bikes:     bikes,
	}, nil
}

type bikeListResponse struct {
	Status struct {
		Result struct {
			Code    string `json:"CODE"`
			Message string `json:"MESSAGE"`
		} `json:"RESULT"`
		Row []row `json:"row"`
	} `json:"rentBikeStatus"`
	Result struct {
		Code    string `json:"CODE"`
		Message string `json:"MESSAGE"`
	} `json:"RESULT"`
	// 범위 밖 요청의 INFO-200 응답은 빈 페이지로 처리한다.
	Code    string `json:"CODE"`
	Message string `json:"MESSAGE"`
}

func (p *Poller) fetchPage(ctx context.Context, start, end int) ([]row, error) {
	url := fmt.Sprintf("%s/%s/json/bikeList/%d/%d/", p.BaseURL, p.key, start, end)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("요청 생성 실패")
	}
	response, err := p.http.Do(request)
	if err != nil {
		// *url.Error 는 키가 든 URL 을 포함하므로 원인만 남긴다.
		var urlErr interface{ Unwrap() error }
		if errors.As(err, &urlErr) {
			err = urlErr.Unwrap()
		}
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	var body bikeListResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("응답 해석 실패: %w", err)
	}
	if body.Code == "INFO-200" {
		return nil, nil // 빈 페이지. 총수가 1,000 의 배수면 마지막 꽉 찬 페이지 다음에 이게 온다.
	}
	if body.Code != "" && body.Code != "INFO-000" {
		return nil, fmt.Errorf("API %s %s", body.Code, body.Message)
	}
	if body.Result.Code != "" && body.Result.Code != "INFO-000" {
		return nil, fmt.Errorf("API %s %s", body.Result.Code, body.Result.Message)
	}
	if body.Status.Result.Code != "INFO-000" {
		return nil, fmt.Errorf("API %s %s", body.Status.Result.Code, body.Status.Result.Message)
	}
	return body.Status.Row, nil
}
