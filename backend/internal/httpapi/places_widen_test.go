package httpapi

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

// widenedCase 는 카카오가 검색어 "가대 창의관" 을 region 근처의 "창의관" 으로 쪼갠 검색이다. found 는 다시 찾는 검색어별 응답이다.
type widenedCase struct {
	name, region string
	main         []string
	found        map[string]string
	shops        *shops.Index
	want         []placeResult
}

var widenedCases = []widenedCase{
	// 정식 이름으로 찾은 곳, 낱말만으로 찾은 곳 순서로 한 번씩 담고 이름이 맞지 않는 곳과 상가는 넣지 않는다.
	{
		name:   "no_matching_place_puts_widened_first",
		region: "서울 성동구 가나대학교",
		main:   []string{kakaoDocument("m1", "다라창의관", "")},
		found: map[string]string{
			"가나대학교 창의관": documentsBody(kakaoDocument("w1", "가나대학교 제2캠퍼스 창의관", ""), kakaoDocument("w2", "마바창의관", "")),
			"창의관":       documentsBody(kakaoDocument("w3", "가나대학교 창의관", ""), kakaoDocument("w1", "가나대학교 제2캠퍼스 창의관", "")),
		},
		shops: shops.New([]shops.Shop{{ID: "1", Name: "가대창의관점", Latitude: 37.5, Longitude: 127.0}}),
		want: []placeResult{
			kakaoPlace("가나대학교 제2캠퍼스 창의관"), kakaoPlace("가나대학교 창의관"), kakaoPlace("다라창의관"),
		},
	},
	// 카카오 결과에 이미 있는 곳은 다시 찾아도 제자리에 둔다.
	{
		name:   "matching_place_keeps_its_rank_before_widened",
		region: "서울 성동구 가나대학교 서울캠퍼스",
		main: []string{kakaoDocument("m1", "다라창의관", ""), kakaoDocument("m2", "가나대학교 창의관", ""),
			kakaoDocument("m3", "마바창의관", ""), kakaoDocument("m4", "가나대학교 창의관 별관", "")},
		found: map[string]string{
			"가나대학교 서울캠퍼스 창의관": documentsBody(kakaoDocument("m4", "가나대학교 창의관 별관", "")),
			"창의관": documentsBody(kakaoDocument("w1", "가나대학교 제2캠퍼스 창의관", "")),
		},
		want: []placeResult{kakaoPlace("다라창의관"), kakaoPlace("가나대학교 창의관"), kakaoPlace("가나대학교 제2캠퍼스 창의관"),
			kakaoPlace("마바창의관"), kakaoPlace("가나대학교 창의관 별관")},
	},
	{
		name:   "district_query_is_not_widened",
		region: "경기 가나시 다라구 마바동",
		main:   []string{kakaoDocument("m1", "다라창의관", "")},
		found:  map[string]string{"창의관": documentsBody(kakaoDocument("w1", "가나대학교 창의관", ""))},
		want:   []placeResult{kakaoPlace("다라창의관")},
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
	got := searchPlaces(t, router, token, "query="+url.QueryEscape("가대 창의관"))
	if !reflect.DeepEqual(got, testCase.want) {
		t.Fatalf("got  %+v\nwant %+v", got, testCase.want)
	}
}

func TestPickWidenedMeasuresDistance(t *testing.T) {
	found := []kakaoPlaceDocument{{ID: "w1", PlaceName: "가나대학교 창의관", X: "127.001", Y: "37.5"}}
	at := searchPoint{latitude: 37.5, longitude: 127.0, ok: true}
	if got := pickWidened("가대 창의관", nil, found, at)[0].Distance; got != "88" {
		t.Fatalf("위치가 있을 때 거리 %q, want 88", got)
	}
	if got := pickWidened("가대 창의관", nil, found, searchPoint{})[0].Distance; got != "" {
		t.Fatalf("위치가 없을 때 거리 %q, want 빈 문자열", got)
	}
}
