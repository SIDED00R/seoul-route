package httpapi

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/popularplaces"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

var gangnamStations = documentsBody(kakaoDocument("s1", "강남역 2호선", "SW8"), kakaoDocument("s2", "강남역 신분당선", "SW8"),
	kakaoDocument("s3", "신논현역 9호선", "SW8"), kakaoDocument("s4", "강남구청역 7호선", "SW8"),
	kakaoDocument("s5", "강남구청역 수인분당선", "SW8"))

var ganaShops = shops.New([]shops.Shop{{ID: "1", Name: "가나식당", Latitude: 37.5, Longitude: 127.0},
	{ID: "2", Name: "원조가나", Latitude: 37.5, Longitude: 127.0}})

var mugyoShops = shops.New([]shops.Shop{
	{ID: "1", Name: "무교동북어국집", Category: "백반/한정식", Address: "서울 중구 을지로1길 38", Latitude: 37.5, Longitude: 127.001},
	{ID: "2", Name: "원조무교동북어", Latitude: 37.5, Longitude: 127.0},
})

var splitQueryKeywordBody = keywordBody("무교동북",
	`{"id":"m1","place_name":"동북보험대리점","x":"126.9790","y":"37.5677","distance":"9000"}`)

type rankCase struct {
	name, query, main, stations string
	shops                       *shops.Index
	want                        []placeResult
}

var rankCases = []rankCase{
	{"region_query_puts_station_then_shops_then_kakao", "query=" + url.QueryEscape("가나"),
		regionBody(kakaoDocument("m1", "다라공원", "")), documentsBody(kakaoDocument("s1", "가나역 2호선", "SW8")), ganaShops,
		[]placeResult{kakaoPlace("가나역 2호선"), kakaoPlace("가나식당"), kakaoPlace("원조가나"), kakaoPlace("다라공원")}},
	{"region_query_adds_prefix_stations_once_per_station", "query=" + url.QueryEscape("강남"),
		regionBody(kakaoDocument("m1", "서울선릉과정릉", ""), kakaoDocument("m2", "압구정로데오거리", "AT4")), gangnamStations, nil,
		[]placeResult{kakaoPlace("강남역 2호선"), kakaoPlace("강남구청역 7호선"), kakaoPlace("서울선릉과정릉"),
			kakaoPlace("압구정로데오거리")}},
	{"keyword_query_boosts_same_name_station_and_drops_kakao_duplicate", "query=" + url.QueryEscape("선릉"),
		keywordBody("선릉", kakaoDocument("m1", "서울선릉과정릉", ""), kakaoDocument("m2", "선릉역 수인분당선", "SW8"),
			kakaoDocument("m3", "멘토즈 선릉역점", "")),
		documentsBody(kakaoDocument("s1", "선릉역 2호선", "SW8"), kakaoDocument("s2", "선정릉역 9호선", "SW8")), nil,
		[]placeResult{kakaoPlace("선릉역 2호선"), kakaoPlace("서울선릉과정릉"), kakaoPlace("멘토즈 선릉역점")}},
	{"top_result_starting_with_query_keeps_kakao_order", "query=" + url.QueryEscape("강남구청"),
		keywordBody("강남구청", kakaoDocument("m1", "강남구청", "PO3"), kakaoDocument("m2", "강남구청역 7호선", "SW8")),
		gangnamStations, nil,
		[]placeResult{kakaoPlace("강남구청"), kakaoPlace("강남구청역 7호선")}},
	{"no_kakao_results_boosts_station", "query=" + url.QueryEscape("가나"),
		keywordBody("가나"), documentsBody(kakaoDocument("s1", "가나역 2호선", "SW8")), nil,
		[]placeResult{kakaoPlace("가나역 2호선")}},
	// 카카오가 검색어를 다른 단어로 쪼개 읽으면(이름에 그대로 든 곳이 없으면) 상가 부분 일치를 앞에 두고 거리를 붙인다.
	{"split_query_puts_shops_before_kakao", "query=" + url.QueryEscape("무교동북") + "&latitude=37.5&longitude=127.0",
		splitQueryKeywordBody, documentsBody(), mugyoShops,
		[]placeResult{
			{
				Name:           "무교동북어국집",
				Address:        "서울 중구 을지로1길 38",
				Category:       "백반/한정식",
				Latitude:       37.5,
				Longitude:      127.001,
				DistanceMeters: 88,
			},
			{Name: "원조무교동북어", Latitude: 37.5, Longitude: 127.0},
			{Name: "동북보험대리점", Latitude: 37.5677, Longitude: 126.979, DistanceMeters: 9000},
		}},
	// 업종 검색은 카카오 업종 경로에 검색어가 있으므로 상가를 섞지 않는다.
	{"category_path_match_skips_shops", "query=" + url.QueryEscape("편의점"),
		keywordBody("편의점",
			`{"id":"1","place_name":"GS25 가나점","category_name":"가정,생활 > 편의점 > GS25","x":"127.0","y":"37.5"}`),
		documentsBody(), shops.New([]shops.Shop{{ID: "1", Name: "가나편의점", Latitude: 37.5, Longitude: 127.0}}),
		[]placeResult{kakaoPlace("GS25 가나점")}},
	{"name_match_ignoring_case_and_spaces_skips_shops", "query=" + url.QueryEscape("gs 25"),
		keywordBody("gs 25", kakaoDocument("1", "GS25 가나점", "")), documentsBody(),
		shops.New([]shops.Shop{{ID: "1", Name: "GS25 다라점", Latitude: 37.5, Longitude: 127.0}}),
		[]placeResult{kakaoPlace("GS25 가나점")}},
}

// kakaoDocument 는 카카오 키워드 검색 결과 한 건의 JSON 이다. code 가 SW8 이면 지하철역이다.
func kakaoDocument(id, name, code string) string {
	return fmt.Sprintf(`{"id":%q,"place_name":%q,"category_group_code":%q,"x":"127.0","y":"37.5"}`, id, name, code)
}

// regionBody 는 카카오가 검색어 전체를 지역 이름으로 읽은 응답이다.
func regionBody(documents ...string) string {
	return `{"meta":{"same_name":{"keyword":"","selected_region":"서울 가나구"}},"documents":[` +
		strings.Join(documents, ",") + `]}`
}

// keywordBody 는 카카오가 검색어를 키워드 query 로 읽은 응답이다.
func keywordBody(query string, documents ...string) string {
	return `{"meta":{"same_name":{"keyword":"` + query + `"}},"documents":[` + strings.Join(documents, ",") + `]}`
}

func documentsBody(documents ...string) string {
	return `{"documents":[` + strings.Join(documents, ",") + `]}`
}

// kakaoPlace 는 kakaoDocument 로 만든 장소가 응답에 나오는 모양이다.
func kakaoPlace(name string) placeResult {
	return placeResult{Name: name, Latitude: 37.5, Longitude: 127.0}
}

func TestRankPlaces(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")
	for _, testCase := range rankCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRankPlaces(t, base, token, testCase)
		})
	}
}

func checkRankPlaces(t *testing.T, base *Server, token string, testCase rankCase) {
	kakao := &kakaoSearch{main: testCase.main, stations: testCase.stations}
	got := searchPlaces(t, searchRouter(t, base, kakao, testCase.shops), token, testCase.query)
	if !reflect.DeepEqual(got, testCase.want) {
		t.Fatalf("got  %+v\nwant %+v", got, testCase.want)
	}
}

// completedCase 는 검색어를 알려진 장소 popular 로 완성했을 때의 순서다. completed 는 완성한 이름별 카카오 응답이다.
type completedCase struct {
	name, query, main string
	popular           []popularplaces.Place
	completed         map[string]string
	shops             *shops.Index
	want              []placeResult
}

var completedCases = []completedCase{
	// 카카오의 지점과 같은 상가는 빼고, 이름이 서로 같은 상가는 둘 다 남긴다.
	{
		name:      "completed_chain_skips_same_shop_but_keeps_namesake_shops",
		query:     "가나벅",
		main:      keywordBody("가나벅"),
		popular:   []popularplaces.Place{{Name: "가나벅스", Score: 100}},
		completed: map[string]string{"가나벅스": keywordBody("가나벅스", kakaoDocument("t1", "가나벅스 다라점", ""))},
		shops: shops.New([]shops.Shop{{ID: "1", Name: "가나벅스 다라", Latitude: 37.5, Longitude: 127.0},
			{ID: "2", Name: "가나벅", Latitude: 37.5, Longitude: 127.0}, {ID: "3", Name: "가나벅", Latitude: 37.5, Longitude: 127.0}}),
		want: []placeResult{kakaoPlace("가나벅스 다라점"), kakaoPlace("가나벅"), kakaoPlace("가나벅")},
	},
	// 검색어가 1위의 업종 이름이 아니라 그 일부면 업종 검색이 아니다.
	{
		name:  "query_inside_brand_category_keeps_known_places",
		query: "가나",
		main: keywordBody("가나",
			`{"id":"m1","place_name":"가나백화점 본점","category_name":"가정,생활 > 백화점 > 가나백화점","x":"127.0","y":"37.5"}`),
		popular:   []popularplaces.Place{{Name: "가나월드", Score: 200}},
		completed: map[string]string{"가나월드": keywordBody("가나월드", kakaoDocument("t1", "가나월드", ""))},
		want:      []placeResult{kakaoPlace("가나월드"), kakaoPlace("가나백화점 본점")},
	},
	{
		name:    "unfinished_word_puts_known_places_before_kakao",
		query:   "타임스",
		main:    keywordBody("타임스", kakaoDocument("m1", "코리아타임스", "")),
		popular: []popularplaces.Place{{Name: "타임스트림", Score: 5}, {Name: "타임스퀘어", Score: 300}},
		completed: map[string]string{
			"타임스퀘어": keywordBody("타임스퀘어", kakaoDocument("t1", "가나 타임스퀘어점", ""), kakaoDocument("t2", "타임스퀘어", "")),
			"타임스트림": keywordBody("타임스트림", kakaoDocument("t3", "타임스트림", "")),
		},
		want: []placeResult{
			kakaoPlace("타임스퀘어"), kakaoPlace("타임스트림"), kakaoPlace("가나 타임스퀘어점"), kakaoPlace("코리아타임스"),
		},
	},
	{
		name:  "query_better_known_than_completion_keeps_kakao_top",
		query: "잠실",
		main: keywordBody("잠실", kakaoDocument("m1", "잠실 1", ""), kakaoDocument("m2", "잠실 2", ""),
			kakaoDocument("m3", "잠실 3", ""), kakaoDocument("m4", "잠실 4", "")),
		popular:   []popularplaces.Place{{Name: "잠실", Score: 800}, {Name: "잠실야구장", Score: 100}},
		completed: map[string]string{"잠실야구장": keywordBody("잠실야구장", kakaoDocument("t1", "잠실야구장", ""))},
		want: []placeResult{
			kakaoPlace("잠실 1"), kakaoPlace("잠실 2"), kakaoPlace("잠실 3"), kakaoPlace("잠실야구장"), kakaoPlace("잠실 4"),
		},
	},
	{
		name:      "finished_name_keeps_kakao_first",
		query:     "강남구청",
		main:      keywordBody("강남구청", kakaoDocument("m1", "강남구청", "")),
		popular:   []popularplaces.Place{{Name: "강남구청역", Score: 100}},
		completed: map[string]string{"강남구청역": keywordBody("강남구청역", kakaoDocument("t1", "강남구청역 7호선", "SW8"))},
		want:      []placeResult{kakaoPlace("강남구청"), kakaoPlace("강남구청역 7호선")},
	},
	{
		name:  "category_query_skips_known_places",
		query: "은행",
		main: keywordBody("은행",
			`{"id":"m1","place_name":"가나은행","category_name":"금융 > 은행","x":"127.0","y":"37.5"}`),
		popular:   []popularplaces.Place{{Name: "은행고등학교", Score: 100}},
		completed: map[string]string{"은행고등학교": keywordBody("은행고등학교", kakaoDocument("t1", "은행고등학교", ""))},
		want:      []placeResult{kakaoPlace("가나은행")},
	},
	{
		name:  "brand_query_puts_better_known_place_first",
		query: "타임",
		main: keywordBody("타임",
			`{"id":"m1","place_name":"타임 가나점","category_name":"패션 > 여성의류 > 타임","x":"127.0","y":"37.5"}`),
		popular:   []popularplaces.Place{{Name: "타임스퀘어", Score: 300}},
		completed: map[string]string{"타임스퀘어": keywordBody("타임스퀘어", kakaoDocument("t1", "타임스퀘어", ""))},
		want:      []placeResult{kakaoPlace("타임스퀘어"), kakaoPlace("타임 가나점")},
	},
	// 정식 이름이 다른 곳은 카카오 1위를 쓰고, 지역 이름으로 읽힌 결과의 1위(그 지역의 명소)는 쓰지 않는다.
	{
		name:    "completed_name_uses_official_place_but_not_region_landmark",
		query:   "가나",
		main:    keywordBody("가나", kakaoDocument("m1", "다라가나", "")),
		popular: []popularplaces.Place{{Name: "가나대병원", Score: 200}, {Name: "가나동", Score: 100}},
		completed: map[string]string{
			"가나대병원": keywordBody("가나대병원", kakaoDocument("t1", "가나대학교병원", "")),
			"가나동":   regionBody(kakaoDocument("t2", "마바공원", "")),
		},
		want: []placeResult{kakaoPlace("가나대학교병원"), kakaoPlace("다라가나")},
	},
}

func TestRankPlacesCompletedNames(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")
	for _, testCase := range completedCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRankPlacesCompletedNames(t, base, token, testCase)
		})
	}
}

func checkRankPlacesCompletedNames(t *testing.T, base *Server, token string, testCase completedCase) {
	kakao := &kakaoSearch{main: testCase.main, stations: documentsBody(), completed: testCase.completed}
	server := freshServer(base)
	server.KakaoKey, server.KakaoBase = "k", kakao.start(t)
	server.PopularPlaces, server.Shops = popularplaces.New(testCase.popular), testCase.shops
	got := searchPlaces(t, server.Router(), token, "query="+url.QueryEscape(testCase.query))
	if !reflect.DeepEqual(got, testCase.want) {
		t.Fatalf("got  %+v\nwant %+v", got, testCase.want)
	}
}
