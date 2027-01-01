package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

// kakaoSearch 는 본 검색, 지하철역 검색(category_group_code=SW8), 완성한 이름의 검색과 넓혀 다시 찾는 검색을 가려 답하는 카카오
// 대역이다. 역 검색 쿼리를 모은다.
type kakaoSearch struct {
	main, stations string
	completed      map[string]string // 완성한 이름이나 다시 찾는 검색어별 응답
	stationQueries []url.Values
}

func (k *kakaoSearch) start(t *testing.T) string {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("category_group_code") == "SW8" {
			k.stationQueries = append(k.stationQueries, query)
			io.WriteString(w, k.stations)
			return
		}
		if body, ok := k.completed[query.Get("query")]; ok {
			io.WriteString(w, body)
			return
		}
		io.WriteString(w, k.main)
	}))
	t.Cleanup(upstream.Close)
	return upstream.URL
}

// searchRouter 는 카카오 대역 kakao 와 상가 목록 index(nil 이면 없음)로 검색하는 라우터다. 토큰은 base 에서 받은 것이 통한다.
func searchRouter(t *testing.T, base *Server, kakao *kakaoSearch, index *shops.Index) http.Handler {
	t.Helper()
	server := freshServer(base)
	server.KakaoKey, server.KakaoBase, server.Shops = "k", kakao.start(t), index
	return server.Router()
}

// placeResult 는 /places/search 응답의 장소 한 건이다.
type placeResult struct {
	Name           string  `json:"name"`
	Address        string  `json:"address"`
	Category       string  `json:"category"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	DistanceMeters int     `json:"distance_meters"`
}

// searchPlaces 는 /places/search 를 부르고 응답의 places 를 돌려준다.
func searchPlaces(t *testing.T, handler http.Handler, token, query string) []placeResult {
	t.Helper()
	recorder, _ := do(t, handler, http.MethodGet, "/places/search?"+query, "", token)
	if recorder.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", recorder.Code, recorder.Body)
	}
	var out struct {
		Places []placeResult `json:"places"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatalf("응답 파싱: %v", err)
	}
	return out.Places
}

// 카카오에 닿지 못하는 상황(DNS·연결 실패)을 흉내 낸다. http.Client 는 이 오류를 url.Error 로 감싸며,
// 그 문자열에는 검색어가 든 요청 URL 이 들어간다.
type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp: lookup dapi.kakao.com: no such host")
}

// logLines 는 로그를 한 줄씩 넘긴다. 여러 고루틴이 남기는 로그를 받는다.
type logLines chan string

func (l logLines) Write(line []byte) (int, error) {
	l <- string(line)
	return len(line), nil
}

func TestHandlePlacesSearch(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")

	// 주소는 도로명 > 지번 순이고, 좌표를 못 읽은 행은 버린다.
	t.Run("kakao_documents_parse_to_places", func(t *testing.T) {
		checkPlacesSearchKakaoDocumentsParseToPlaces(t, base, token)
	})
	t.Run("station_search_queries_name_with_station_suffix", func(t *testing.T) {
		checkPlacesSearchStationSearchQueriesNameWithStationSuffix(t, base, token)
	})
	t.Run("failed_kakao_call_keeps_query_out_of_logs", func(t *testing.T) {
		checkPlacesSearchFailedKakaoCallKeepsQueryOutOfLogs(t, base, token)
	})
}

func checkPlacesSearchKakaoDocumentsParseToPlaces(t *testing.T, base *Server, token string) {
	kakao := &kakaoSearch{main: `{"documents":[
			{"place_name":"서울역","road_address_name":"서울 중구 세종대로 2","address_name":"서울 중구 남대문로5가 73",
			 "category_group_name":"지하철역","x":"126.9707","y":"37.5547","distance":"140"},
			{"place_name":"주소만","road_address_name":"","address_name":"서울 중구 어딘가","x":"127.0","y":"37.5"},
			{"place_name":"좌표 깨짐","address_name":"서울","x":"x","y":"y"}]}`}
	got := searchPlaces(t, searchRouter(t, base, kakao, nil), token, "query="+url.QueryEscape("서울역"))
	want := []placeResult{
		{
			Name:           "서울역",
			Address:        "서울 중구 세종대로 2",
			Category:       "지하철역",
			Latitude:       37.5547,
			Longitude:      126.9707,
			DistanceMeters: 140,
		},
		{Name: "주소만", Address: "서울 중구 어딘가", Latitude: 37.5, Longitude: 127.0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func checkPlacesSearchStationSearchQueriesNameWithStationSuffix(t *testing.T, base *Server, token string) {
	kakao := &kakaoSearch{main: regionBody(kakaoDocument("m1", "가나공원", "")), stations: documentsBody()}
	searchPlaces(t, searchRouter(t, base, kakao, nil), token, "query="+url.QueryEscape("가나"))
	if len(kakao.stationQueries) != 1 || kakao.stationQueries[0].Get("query") != "가나역" {
		t.Fatalf("역 검색 쿼리=%v, want query=가나역 한 번", kakao.stationQueries)
	}
}

func checkPlacesSearchFailedKakaoCallKeepsQueryOutOfLogs(t *testing.T, base *Server, token string) {
	logs := make(logLines, 3)
	server := freshServer(base)
	server.KakaoKey, server.HTTP = "k", &http.Client{Transport: failingTransport{}}
	server.Log = slog.New(slog.NewTextHandler(logs, nil))
	recorder, out := do(t, server.Router(), http.MethodGet,
		"/places/search?query=%EB%B9%84%EB%B0%80%EC%9E%A5%EC%86%8C", "", token)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("code=%d body=%v, want 502", recorder.Code, out)
	}
	// 역 검색은 응답이 나간 뒤에 실패를 남길 수 있어 본 검색, 역 검색, 요청 로그의 세 줄을 모두 기다린다.
	if got := <-logs + <-logs + <-logs; strings.Contains(got, "비밀장소") || strings.Contains(got, "%EB%B9%84") {
		t.Fatalf("로그에 검색어가 남았다: %s", got)
	}
}
