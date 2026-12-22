package httpapi

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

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
	{"boosted_station_listed_once_by_id", "query=" + url.QueryEscape("가나"),
		regionBody(kakaoDocument("m1", "가나공원", ""), kakaoDocument("s1", "가나역 2호선", "")),
		documentsBody(kakaoDocument("s1", "가나역 2호선", "SW8")), nil,
		[]placeResult{kakaoPlace("가나역 2호선"), kakaoPlace("가나공원")}},
	{"empty_ids_not_treated_as_same_place", "query=" + url.QueryEscape("가나"),
		keywordBody("가나", kakaoDocument("", "가나 하나", ""), kakaoDocument("", "가나 둘", "")), documentsBody(), nil,
		[]placeResult{kakaoPlace("가나 하나"), kakaoPlace("가나 둘")}},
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
	{"missing_shop_index_returns_kakao_only", "query=" + url.QueryEscape("무교동북") + "&latitude=37.5&longitude=127.0",
		splitQueryKeywordBody, documentsBody(), nil,
		[]placeResult{{Name: "동북보험대리점", Latitude: 37.5677, Longitude: 126.979, DistanceMeters: 9000}}},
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
