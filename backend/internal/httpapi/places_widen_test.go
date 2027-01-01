package httpapi

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

// widenedCase 는 카카오가 검색어 "가대 창의관" 을 region 근처의 "창의관" 으로 쪼갠 검색이다. found 는 다시 찾는 검색어별 응답이고
// location 은 요청에 붙이는 사용자 위치다.
type widenedCase struct {
	name, region, location string
	main                   []string
	found                  map[string]string
	shops                  *shops.Index
	want                   []placeResult
}

var widenedCases = []widenedCase{
	// 글자가 차례로 맞아도 다른 학교("가나시립대학교")이거나 낱말이 없는 건물은 넣지 않는다.
	{
		name:   "no_school_result_puts_same_school_first",
		region: "서울 성동구 가나대학교 서울캠퍼스",
		main:   []string{kakaoDocument("m1", "다라창의관", "")},
		found: map[string]string{
			"가나대학교 창의관": documentsBody(kakaoDocument("w1", "가나대학교 제2캠퍼스 창의관", ""), kakaoDocument("w2", "가나시립대학교 창의관", "")),
			"창의관":       documentsBody(kakaoDocument("w3", "가나대학교 본관", ""), kakaoDocument("w4", "가나대학교 창의관", "")),
		},
		want: []placeResult{kakaoPlace("가나대학교 제2캠퍼스 창의관"), kakaoPlace("가나대학교 창의관"), kakaoPlace("다라창의관")},
	},
	// 카카오 결과에 이미 있는 곳은 다시 찾아도 제자리에 둔다.
	{
		name:   "school_results_stay_before_widened",
		region: "서울 성동구 가나대학교",
		main: []string{kakaoDocument("m1", "다라창의관", ""), kakaoDocument("m2", "가나대학교 우정원", ""),
			kakaoDocument("m3", "GS25 가대점", ""), kakaoDocument("m6", "가나대학교 본관", ""),
			kakaoDocument("m4", "마바창의관", ""), kakaoDocument("m5", "가나대학교 창의관 별관", "")},
		found: map[string]string{"창의관": documentsBody(kakaoDocument("m5", "가나대학교 창의관 별관", ""),
			kakaoDocument("w1", "가나대학교 제2캠퍼스 창의관", ""))},
		want: []placeResult{kakaoPlace("다라창의관"), kakaoPlace("가나대학교 우정원"), kakaoPlace("GS25 가대점"),
			kakaoPlace("가나대학교 본관"), kakaoPlace("가나대학교 제2캠퍼스 창의관"), kakaoPlace("마바창의관"),
			kakaoPlace("가나대학교 창의관 별관")},
	},
	{
		name:   "short_school_name_matches_official_name",
		region: "서울 동작구 가대",
		main:   []string{kakaoDocument("m1", "다라창의관", "")},
		found: map[string]string{"창의관": documentsBody(kakaoDocument("w1", "다라대학교 창의관", ""),
			kakaoDocument("w2", "가나대학교 창의관", ""))},
		want: []placeResult{kakaoPlace("가나대학교 창의관"), kakaoPlace("다라창의관")},
	},
	{
		name:   "university_hospital_is_not_widened",
		region: "경기 가나시 가나대학교병원",
		main:   []string{kakaoDocument("m1", "다라창의관", "")},
		found:  map[string]string{"창의관": documentsBody(kakaoDocument("w1", "가나대학교 창의관", ""))},
		want:   []placeResult{kakaoPlace("다라창의관")},
	},
	{
		name:   "widened_search_keeps_only_same_name_shop",
		region: "서울 성동구 가나대학교",
		found:  map[string]string{"창의관": documentsBody(kakaoDocument("w1", "가나대학교 창의관", ""))},
		shops: shops.New([]shops.Shop{{ID: "1", Name: "가대창의관점", Latitude: 37.5, Longitude: 127.0},
			{ID: "2", Name: "가대창의관", Latitude: 37.5, Longitude: 127.0}}),
		want: []placeResult{kakaoPlace("가대창의관"), kakaoPlace("가나대학교 창의관")},
	},
	{
		name:     "located_search_measures_distance",
		region:   "서울 성동구 가나대학교",
		location: "&latitude=37.5&longitude=127.001",
		found:    map[string]string{"창의관": documentsBody(kakaoDocument("w1", "가나대학교 창의관", ""))},
		want:     []placeResult{{Name: "가나대학교 창의관", Latitude: 37.5, Longitude: 127.0, DistanceMeters: 88}},
	},
}

func TestRankPlacesWidenedSearch(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")
	for _, testCase := range widenedCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRankPlacesWidenedSearch(t, base, token, testCase)
		})
	}
}

func checkRankPlacesWidenedSearch(t *testing.T, base *Server, token string, testCase widenedCase) {
	main := `{"meta":{"same_name":{"keyword":"창의관","selected_region":"` + testCase.region + `"}},"documents":[` +
		strings.Join(testCase.main, ",") + `]}`
	kakao := &kakaoSearch{main: main, stations: documentsBody(), completed: testCase.found}
	router := searchRouter(t, base, kakao, testCase.shops)
	got := searchPlaces(t, router, token, "query="+url.QueryEscape("가대 창의관")+testCase.location)
	if !reflect.DeepEqual(got, testCase.want) {
		t.Fatalf("got  %+v\nwant %+v", got, testCase.want)
	}
}
