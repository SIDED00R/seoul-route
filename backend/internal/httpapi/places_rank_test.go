package httpapi

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

// kakaoDoc 은 카카오 키워드 검색 결과 한 건의 JSON 이다. code 가 SW8 이면 지하철역이다.
func kakaoDoc(id, name, code string) string {
	return fmt.Sprintf(`{"id":%q,"place_name":%q,"category_group_code":%q,"x":"127.0","y":"37.5"}`, id, name, code)
}

// regionBody 는 카카오가 검색어 전체를 지역 이름으로 읽은 응답이다.
func regionBody(docs ...string) string {
	return `{"meta":{"same_name":{"keyword":"","selected_region":"서울 가나구"}},"documents":[` +
		strings.Join(docs, ",") + `]}`
}

// keywordBody 는 카카오가 검색어를 키워드 query 로 읽은 응답이다.
func keywordBody(query string, docs ...string) string {
	return `{"meta":{"same_name":{"keyword":"` + query + `"}},"documents":[` + strings.Join(docs, ",") + `]}`
}

func docsBody(docs ...string) string { return `{"documents":[` + strings.Join(docs, ",") + `]}` }

// kakaoPlace 는 kakaoDoc 으로 만든 장소가 응답에 나오는 모양이다.
func kakaoPlace(name string) Place { return Place{Name: name, Latitude: 37.5, Longitude: 127.0} }

func TestRankPlaces(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")
	gangnamStations := docsBody(kakaoDoc("s1", "강남역 2호선", "SW8"), kakaoDoc("s2", "강남역 신분당선", "SW8"),
		kakaoDoc("s3", "신논현역 9호선", "SW8"), kakaoDoc("s4", "강남구청역 7호선", "SW8"),
		kakaoDoc("s5", "강남구청역 수인분당선", "SW8"))
	ganaShops := shops.New([]shops.Shop{{ID: "1", Name: "가나식당", Latitude: 37.5, Longitude: 127.0},
		{ID: "2", Name: "원조가나", Latitude: 37.5, Longitude: 127.0}})
	mugyoShops := shops.New([]shops.Shop{
		{ID: "1", Name: "무교동북어국집", Category: "백반/한정식", Address: "서울 중구 을지로1길 38", Latitude: 37.5, Longitude: 127.001},
		{ID: "2", Name: "원조무교동북어", Latitude: 37.5, Longitude: 127.0},
	})
	split := keywordBody("무교동북",
		`{"id":"m1","place_name":"동북보험대리점","x":"126.9790","y":"37.5677","distance":"9000"}`)
	cases := []struct {
		name, query, main, stations string
		shops                       *shops.Index
		want                        []Place
	}{
		{"region_query_puts_station_then_shops_then_kakao", "query=" + url.QueryEscape("가나"),
			regionBody(kakaoDoc("m1", "다라공원", "")), docsBody(kakaoDoc("s1", "가나역 2호선", "SW8")), ganaShops,
			[]Place{kakaoPlace("가나역 2호선"), kakaoPlace("가나식당"), kakaoPlace("원조가나"), kakaoPlace("다라공원")}},
		{"region_query_adds_prefix_stations_once_per_station", "query=" + url.QueryEscape("강남"),
			regionBody(kakaoDoc("m1", "서울선릉과정릉", ""), kakaoDoc("m2", "압구정로데오거리", "AT4")), gangnamStations, nil,
			[]Place{kakaoPlace("강남역 2호선"), kakaoPlace("강남구청역 7호선"), kakaoPlace("서울선릉과정릉"),
				kakaoPlace("압구정로데오거리")}},
		{"keyword_query_boosts_same_name_station_and_drops_kakao_duplicate", "query=" + url.QueryEscape("선릉"),
			keywordBody("선릉", kakaoDoc("m1", "서울선릉과정릉", ""), kakaoDoc("m2", "선릉역 수인분당선", "SW8"),
				kakaoDoc("m3", "멘토즈 선릉역점", "")),
			docsBody(kakaoDoc("s1", "선릉역 2호선", "SW8"), kakaoDoc("s2", "선정릉역 9호선", "SW8")), nil,
			[]Place{kakaoPlace("선릉역 2호선"), kakaoPlace("서울선릉과정릉"), kakaoPlace("멘토즈 선릉역점")}},
		{"top_result_starting_with_query_keeps_kakao_order", "query=" + url.QueryEscape("강남구청"),
			keywordBody("강남구청", kakaoDoc("m1", "강남구청", "PO3"), kakaoDoc("m2", "강남구청역 7호선", "SW8")),
			gangnamStations, nil,
			[]Place{kakaoPlace("강남구청"), kakaoPlace("강남구청역 7호선")}},
		{"no_kakao_results_boosts_station", "query=" + url.QueryEscape("가나"),
			keywordBody("가나"), docsBody(kakaoDoc("s1", "가나역 2호선", "SW8")), nil,
			[]Place{kakaoPlace("가나역 2호선")}},
		{"boosted_station_listed_once_by_id", "query=" + url.QueryEscape("가나"),
			regionBody(kakaoDoc("m1", "가나공원", ""), kakaoDoc("s1", "가나역 2호선", "")),
			docsBody(kakaoDoc("s1", "가나역 2호선", "SW8")), nil,
			[]Place{kakaoPlace("가나역 2호선"), kakaoPlace("가나공원")}},
		{"empty_ids_not_treated_as_same_place", "query=" + url.QueryEscape("가나"),
			keywordBody("가나", kakaoDoc("", "가나 하나", ""), kakaoDoc("", "가나 둘", "")), docsBody(), nil,
			[]Place{kakaoPlace("가나 하나"), kakaoPlace("가나 둘")}},
		// 카카오가 검색어를 다른 단어로 쪼개 읽으면(이름에 그대로 든 곳이 없으면) 상가 부분 일치를 앞에 두고 거리를 붙인다.
		{"split_query_puts_shops_before_kakao", "query=" + url.QueryEscape("무교동북") + "&latitude=37.5&longitude=127.0",
			split, docsBody(), mugyoShops,
			[]Place{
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
			split, docsBody(), nil,
			[]Place{{Name: "동북보험대리점", Latitude: 37.5677, Longitude: 126.979, DistanceMeters: 9000}}},
		// 업종 검색은 카카오 업종 경로에 검색어가 있으므로 상가를 섞지 않는다.
		{"category_path_match_skips_shops", "query=" + url.QueryEscape("편의점"),
			keywordBody("편의점",
				`{"id":"1","place_name":"GS25 가나점","category_name":"가정,생활 > 편의점 > GS25","x":"127.0","y":"37.5"}`),
			docsBody(), shops.New([]shops.Shop{{ID: "1", Name: "가나편의점", Latitude: 37.5, Longitude: 127.0}}),
			[]Place{kakaoPlace("GS25 가나점")}},
		{"name_match_ignoring_case_and_spaces_skips_shops", "query=" + url.QueryEscape("gs 25"),
			keywordBody("gs 25", kakaoDoc("1", "GS25 가나점", "")), docsBody(),
			shops.New([]shops.Shop{{ID: "1", Name: "GS25 다라점", Latitude: 37.5, Longitude: 127.0}}),
			[]Place{kakaoPlace("GS25 가나점")}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			kakao := &kakaoSearch{main: testCase.main, stations: testCase.stations}
			if got := searchPlaces(t, searchRouter(t, base, kakao, testCase.shops), token, testCase.query); !reflect.DeepEqual(
				got,
				testCase.want,
			) {
				t.Fatalf("got  %+v\nwant %+v", got, testCase.want)
			}
		})
	}
}
