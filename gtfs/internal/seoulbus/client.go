// Package seoulbus 는 서울시 버스 노선정보조회 API(ws.bus.go.kr/api/rest/busRouteInfo)의 클라이언트다.
package seoulbus

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 서울시 버스 API는 HTTP 엔드포인트를 사용한다.
const baseURL = "http://ws.bus.go.kr/api/rest/busRouteInfo"

// ErrQuota 는 공공데이터포털 일일 한도 초과(reason 22) 또는 키 거부다. 호출자는 중단하고 다음 날 재개한다.
var ErrQuota = errors.New("seoulbus: 일일 한도 초과 또는 키 거부")

// Route 는 getBusRouteList 의 한 행이다.
type Route struct {
	ID               string `json:"busRouteId"`
	Name             string `json:"busRouteNm"`
	Abbreviation     string `json:"busRouteAbrv"`
	Type             string `json:"routeType"` // 1 공항 2 마을 3 간선 4 지선 5 순환 6 광역 7 인천 8 경기 (API 코드)
	StartName        string `json:"stStationNm"`
	EndName          string `json:"edStationNm"`
	FirstBus         string `json:"firstBusTm"` // yyyyMMddHHmmss
	LastBus          string `json:"lastBusTm"`
	TermMinutes      string `json:"term"` // 배차간격(분)
	LengthKilometers string `json:"length"`
	Corp             string `json:"corpNm"`
}

// Stop 은 getStaionByRoute 의 한 행이다.
type Stop struct {
	Sequence        string `json:"seq"`
	StationID       string `json:"station"` // 정류소 고유 ID
	ARSID           string `json:"arsId"`
	Name            string `json:"stationNm"`
	Longitude       string `json:"gpsX"`
	Latitude        string `json:"gpsY"`
	SectionDistance string `json:"fullSectDist"` // 직전 정류장부터 거리(m). 첫 정류장은 0
	SectionSpeed    string `json:"sectSpd"`      // 구간 평균속도(km/h). 0 이면 결측
	BeginTime       string `json:"beginTm"`      // 정류장별 첫차 통과시각 HH:MM. 첫 정류장은 ":"
	LastTime        string `json:"lastTm"`
	Direction       string `json:"direction"`
	TurnaroundFlag  string `json:"transYn"` // Y = 회차 지점
}

// PathPoint 는 getRoutePath 의 한 행: 노선이 실제로 달리는 도로 위의 점. No 순서로 기점에서 종점까지 이어진다.
type PathPoint struct {
	No        string `json:"no"`
	Longitude string `json:"gpsX"`
	Latitude  string `json:"gpsY"`
}

type messageHeader struct {
	HeaderCode    string `json:"headerCd"`
	HeaderMessage string `json:"headerMsg"`
}

type routeListResponse struct {
	MessageHeader messageHeader `json:"msgHeader"`
	MessageBody   struct {
		ItemList []Route `json:"itemList"`
	} `json:"msgBody"`
}

type stopListResponse struct {
	MessageHeader messageHeader `json:"msgHeader"`
	MessageBody   struct {
		ItemList []Stop `json:"itemList"`
	} `json:"msgBody"`
}

type pathResponse struct {
	MessageHeader messageHeader `json:"msgHeader"`
	MessageBody   struct {
		ItemList []PathPoint `json:"itemList"`
	} `json:"msgBody"`
}

// Client 는 응답을 cacheDirectory 에 JSON 으로 저장하고, Refetch 가 아니면 캐시가 있을 때 API 를 부르지 않는다.
type Client struct {
	Key            string
	CacheDirectory string
	HTTP           *http.Client
	MinGap         time.Duration // 연속 호출 최소 간격
	// Refetch 면 캐시가 있어도 API 를 부르고, 성공한 응답으로만 캐시를 덮어쓴다(실패하면 이전 파일이 남는다).
	Refetch bool
	last    time.Time
}

func New(key, cacheDirectory string) *Client {
	return &Client{Key: key, CacheDirectory: cacheDirectory, HTTP: &http.Client{Timeout: 60 * time.Second},
		MinGap: 200 * time.Millisecond}
}

// AllRoutes 는 숫자별 노선 검색 결과를 합쳐 전체 노선을 만든다.
func (c *Client) AllRoutes() ([]Route, error) {
	seen := map[string]Route{}
	for _, digit := range "0123456789" {
		var response routeListResponse
		query := url.Values{"strSrch": {string(digit)}}
		if err := c.get("getBusRouteList", query, "routes_"+string(digit)+".json", &response); err != nil {
			return nil, err
		}
		for _, route := range response.MessageBody.ItemList {
			seen[route.ID] = route
		}
	}
	out := make([]Route, 0, len(seen))
	for _, route := range seen {
		out = append(out, route)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// StopsByRoute 는 노선의 경유 정류장을 순서대로 돌려준다.
func (c *Client) StopsByRoute(routeID string) ([]Stop, error) {
	var response stopListResponse
	query := url.Values{"busRouteId": {routeID}}
	if err := c.get("getStaionByRoute", query, "stops_"+routeID+".json", &response); err != nil {
		return nil, err
	}
	stops := response.MessageBody.ItemList
	sort.SliceStable(stops, func(i, j int) bool { return parseDigits(stops[i].Sequence) < parseDigits(stops[j].Sequence) })
	return stops, nil
}

// RoutePath 는 노선 경로의 점들을 순서대로 돌려준다. 경로가 없는 노선은 빈 목록이다.
func (c *Client) RoutePath(routeID string) ([]PathPoint, error) {
	var response pathResponse
	if err := c.get("getRoutePath", url.Values{"busRouteId": {routeID}}, "path_"+routeID+".json", &response); err != nil {
		return nil, err
	}
	points := response.MessageBody.ItemList
	sort.SliceStable(points, func(i, j int) bool { return parseDigits(points[i].No) < parseDigits(points[j].No) })
	return points, nil
}

// Cached 는 캐시 파일 존재 여부만 본다(fetch 진행률 계산용).
func (c *Client) Cached(name string) bool {
	_, err := os.Stat(filepath.Join(c.CacheDirectory, name))
	return err == nil
}

// CachedAt 은 캐시 파일을 마지막으로 받은 시각이다. 없으면 false.
func (c *Client) CachedAt(name string) (time.Time, bool) {
	info, err := os.Stat(filepath.Join(c.CacheDirectory, name))
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

func (c *Client) get(operation string, query url.Values, cacheName string, out any) error {
	path := filepath.Join(c.CacheDirectory, cacheName)
	if data, err := os.ReadFile(path); err == nil && !c.Refetch {
		return json.Unmarshal(data, out)
	}
	if wait := c.MinGap - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	query.Set("serviceKey", c.Key)
	query.Set("resultType", "json")
	response, err := c.HTTP.Get(baseURL + "/" + operation + "?" + query.Encode())
	c.last = time.Now()
	if err != nil {
		// *url.Error 의 Error() 는 키가 든 요청 URL 전체를 포함한다 → 원인(e.Err)만 래핑한다.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("%s: %w", operation, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	if err := checkResponse(operation, response.StatusCode, body); err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	if err := os.MkdirAll(c.CacheDirectory, 0o755); err != nil {
		return err
	}
	return writeAtomic(path, body)
}

// checkResponse 는 HTTP 상태, 게이트웨이 오류 XML, msgHeader 의 headerCd 순으로 응답이 정상인지 본다.
func checkResponse(operation string, statusCode int, body []byte) error {
	// 2xx 가 아니면 상태와 본문 첫 줄을 오류로 낸다(본문에 키는 없다). 실측: 상세기능별 일일 트래픽(1,000건)을 넘긴
	// 조회는 msgHeader 없이 HTTP 401 "유효하지 않은 서비스키입니다: 등록되지 않은 서비스키" 로 답한다. 노선 오류로 내고
	// 받기 전체를 멈추지는 않는다 — fetch -budget 이 한도 안에서만 부른다.
	if statusCode < 200 || statusCode > 299 {
		return fmt.Errorf("%s: HTTP %d %s", operation, statusCode, firstLine(body))
	}
	// 게이트웨이 오류는 XML(OpenAPI_ServiceResponse) 로 온다. 키는 URL 에만 있으므로 본문 출력은 안전하다.
	if strings.Contains(string(body), "OpenAPI_ServiceResponse") {
		if strings.Contains(string(body), "LIMITED_NUMBER_OF_SERVICE_REQUESTS_EXCEEDS_ERROR") ||
			strings.Contains(string(body), "SERVICE_KEY_IS_NOT_REGISTERED_ERROR") ||
			strings.Contains(string(body), "SERVICE ACCESS DENIED") {
			return fmt.Errorf("%w: %s", ErrQuota, firstLine(body))
		}
		return fmt.Errorf("%s: 게이트웨이 오류: %s", operation, firstLine(body))
	}
	var header struct {
		MessageHeader messageHeader `json:"msgHeader"`
	}
	if err := json.Unmarshal(body, &header); err != nil {
		return fmt.Errorf("%s: JSON 아님: %.120s", operation, body)
	}
	if header.MessageHeader.HeaderCode != "0" && header.MessageHeader.HeaderCode != "4" { // 4 = 결과 없음
		return fmt.Errorf("%s: headerCd=%s %s", operation, header.MessageHeader.HeaderCode,
			header.MessageHeader.HeaderMessage)
	}
	return nil
}

func firstLine(data []byte) string {
	text := strings.TrimSpace(string(data))
	if i := strings.IndexByte(text, '\n'); i > 0 {
		text = text[:i]
	}
	if len(text) > 160 {
		text = text[:160]
	}
	return text
}

func parseDigits(text string) int {
	number := 0
	for _, character := range strings.TrimSpace(text) {
		if character < '0' || character > '9' {
			break
		}
		number = number*10 + int(character-'0')
	}
	return number
}
