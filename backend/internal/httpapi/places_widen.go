package httpapi

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

const (
	// widenedMax: 넓혀 다시 찾은 곳을 더하는 수. 나머지 자리는 카카오 결과다.
	widenedMax = 5
	// districtSuffixes: 행정구역 이름의 끝 글자.
	districtSuffixes = "시군구읍면동"
)

// narrowedPlace 는 카카오가 검색어를 "장소 + 낱말" 로 쪼개 그 장소 근처에서만 찾았을 때 그 장소의 정식 이름이다("한대 창의관" →
// keyword "창의관", selected_region "서울 성동구 한양대학교", 실측). 행정구역으로 좁혔거나("강남 약국") 좁히지 않았으면 빈 문자열.
func narrowedPlace(result kakaoKeywordResult) string {
	words := strings.Fields(result.Meta.SameName.SelectedRegion)
	if result.Meta.SameName.Keyword == "" || len(words) == 0 {
		return ""
	}
	words = words[1:] // 시·도
	for len(words) > 0 {
		last, _ := utf8.DecodeLastRuneInString(words[0])
		if !strings.ContainsRune(districtSuffixes, last) {
			break
		}
		words = words[1:]
	}
	return strings.Join(words, " ")
}

// startWidenedSearches 는 카카오가 장소 한 곳 근처로 좁힌 검색을 두 가지로 다시 시작한다. 정식 이름으로 찾으면 카카오가 이름이
// 같은 다른 곳(다른 캠퍼스)을 고르기도 하고, 낱말만으로 찾으면 어느 한 곳으로 좁히지 않는다. 정식 이름은 위치 없이 찾는다.
// 위치가 있으면 카카오가 늘 가까운 캠퍼스를 고른다(실측). 좁히지 않은 검색이면 없다.
func (s *Server) startWidenedSearches(
	ctx context.Context, main kakaoKeywordResult, at searchPoint,
) []<-chan kakaoKeywordResult {
	place, keyword := narrowedPlace(main), main.Meta.SameName.Keyword
	if place == "" {
		return nil
	}
	return []<-chan kakaoKeywordResult{
		s.startBoostSearch(ctx, "kakao search full place name", searchPoint{}.keywordParameters(place+" "+keyword, "")),
		s.startBoostSearch(ctx, "kakao search without place", at.keywordParameters(keyword, "")),
	}
}

// pickWidened 는 다시 찾은 결과 found 에서 본 검색 main 에 없고 이름이 검색어와 맞는 곳을 고르고, 사용자 위치 at 에서의 거리를
// 채운다(위치 없이 찾은 곳에는 카카오가 거리를 주지 않는다).
func pickWidened(query string, main, found []kakaoPlaceDocument, at searchPoint) []kakaoPlaceDocument {
	seen := map[string]bool{}
	for _, document := range main {
		seen[document.ID] = true
	}
	var picked []kakaoPlaceDocument
	for _, document := range found {
		if len(picked) < widenedMax && !seen[document.ID] && abbreviates(query, document.PlaceName) {
			seen[document.ID] = true
			document.Distance = at.distanceTo(document)
			picked = append(picked, document)
		}
	}
	return picked
}

// distanceTo 는 document 까지의 직선거리(m)를 카카오 응답처럼 글자로 돌려준다. 위치가 없거나 좌표를 못 읽으면 빈 문자열.
func (p searchPoint) distanceTo(document kakaoPlaceDocument) string {
	longitude, errX := strconv.ParseFloat(document.X, 64)
	latitude, errY := strconv.ParseFloat(document.Y, 64)
	if !p.ok || errX != nil || errY != nil {
		return ""
	}
	return strconv.Itoa(int(math.Round(geo.DistanceMeters(p.latitude, p.longitude, latitude, longitude))))
}

// insertWidened 는 본 검색 결과에서 이름이 검색어와 맞는 첫 곳 바로 뒤에, 그런 곳이 없으면 맨 앞에 다시 찾은 곳을 끼운다.
func insertWidened(search placeSearch) []kakaoPlaceDocument {
	main := search.main.Documents
	at := 1 + slices.IndexFunc(main, func(document kakaoPlaceDocument) bool {
		return abbreviates(search.query, document.PlaceName)
	})
	return slices.Concat(main[:at], search.widened, main[at:])
}

// abbreviates 는 query 가 name 을 줄여 쓴 말일 수 있는지다: query 의 글자가 name 에 차례로 다 있다(공백·대소문자 무시,
// "한대 창의관" → 한양대학교 ERICA캠퍼스 창의관).
func abbreviates(query, name string) bool {
	rest := shops.Key(name)
	for _, letter := range shops.Key(query) {
		i := strings.IndexRune(rest, letter)
		if i < 0 {
			return false
		}
		rest = rest[i+utf8.RuneLen(letter):]
	}
	return true
}
