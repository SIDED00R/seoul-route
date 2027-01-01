package httpapi

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

const (
	// widenedMax: 그 학교에서 다시 찾은 곳을 더하는 수. 나머지 자리는 카카오 결과다.
	widenedMax = 5
	// schoolSuffix: 학교의 정식 이름이 끝나고 그 안의 건물 이름이 시작하는 자리.
	schoolSuffix = "대학교"
)

// schoolPattern 은 카카오가 읽어 낸 지역("서울 관악구 서울대학교 관악캠퍼스", "서울 동작구 중대")에서 학교 이름을 찾는다.
var schoolPattern = regexp.MustCompile(`\S+?대학교|\S+대$`)

// narrowedSchool 은 카카오가 검색어를 "학교 + 낱말" 로 쪼개 그 학교 근처에서만 찾았을 때 그 학교 이름이다("한대 창의관" →
// keyword "창의관", selected_region "서울 성동구 한양대학교", 실측). 지역에 "…대학교" 가 들었거나 지역이 "…대" 로 끝나면 학교로
// 보고, 아니면 빈 문자열이다. 대학병원은 학교와 다른 곳이라 뺀다("아주대병원 주차장").
func narrowedSchool(result kakaoKeywordResult) string {
	region := result.Meta.SameName.SelectedRegion
	if result.Meta.SameName.Keyword == "" || strings.HasSuffix(region, "병원") {
		return ""
	}
	return schoolPattern.FindString(region)
}

// startWidenedSearches 는 카카오가 한 캠퍼스 근처로 좁힌 검색을 두 가지로 다시 시작한다. 학교 이름으로 찾으면 카카오가 다른
// 캠퍼스를 고르기도 하고, 낱말만으로 찾으면 어느 한 곳으로 좁히지 않는다. 학교 이름은 위치 없이 찾는다. 위치가 있으면 카카오가
// 가까운 캠퍼스를 고르기도 한다(실측). 좁히지 않은 검색이면 없다.
func (s *Server) startWidenedSearches(
	ctx context.Context, main kakaoKeywordResult, at searchPoint,
) []<-chan kakaoKeywordResult {
	school, keyword := narrowedSchool(main), main.Meta.SameName.Keyword
	if school == "" {
		return nil
	}
	return []<-chan kakaoKeywordResult{
		s.startBoostSearch(ctx, "kakao search school", searchPoint{}.keywordParameters(school+" "+keyword, "")),
		s.startBoostSearch(ctx, "kakao search without school", at.keywordParameters(keyword, "")),
	}
}

// pickWidened 는 다시 찾은 결과 found 에서 본 검색 main 에 없는 그 학교의 건물을 고르고, 사용자 위치 at 에서의 거리를 채운다
// (위치 없이 찾은 곳에는 카카오가 거리를 주지 않는다).
func pickWidened(main kakaoKeywordResult, found []kakaoPlaceDocument, at searchPoint) []kakaoPlaceDocument {
	school, keyword := narrowedSchool(main), main.Meta.SameName.Keyword
	seen := map[string]bool{}
	for _, document := range main.Documents {
		seen[document.ID] = true
	}
	var picked []kakaoPlaceDocument
	for _, document := range found {
		building, ok := buildingOf(school, document.PlaceName)
		if len(picked) < widenedMax && !seen[document.ID] && ok && abbreviates(keyword, building) {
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

// insertWidened 는 본 검색 결과에서 처음으로 이어지는 그 학교 결과들 바로 뒤에, 없으면 맨 앞에 다시 찾은 곳을 끼운다. 그 학교
// 결과는 그 학교의 건물이거나 이름에 사용자가 친 학교 이름이 그대로 든 곳("GS25 서울대중앙도서관점")이다.
func insertWidened(search placeSearch) []kakaoPlaceDocument {
	main, school := search.main.Documents, narrowedSchool(search.main)
	typed := strings.TrimSuffix(shops.Key(search.query), shops.Key(search.main.Meta.SameName.Keyword))
	isSchool := func(document kakaoPlaceDocument) bool {
		_, ok := buildingOf(school, document.PlaceName)
		return ok || strings.Contains(shops.Key(document.PlaceName), typed)
	}
	at := max(0, slices.IndexFunc(main, isSchool))
	for at < len(main) && isSchool(main[at]) {
		at++
	}
	return slices.Concat(main[:at], search.widened, main[at:])
}

// buildingOf 는 name 이 school 의 건물이면 학교 이름 뒤의 이름을 돌려준다("한양대학교 ERICA캠퍼스 창의관" → erica캠퍼스창의관).
// school 이 줄임말이면("중대") 정식 이름("중앙대학교")이 그 글자를 차례로 품어야 한다.
func buildingOf(school, name string) (string, bool) {
	official, building, found := strings.Cut(shops.Key(name), schoolSuffix)
	if short, isOfficial := strings.CutSuffix(school, schoolSuffix); isOfficial {
		return building, found && official == short
	}
	return building, found && school != "" && abbreviates(strings.TrimSuffix(school, "대"), official)
}

// abbreviates 는 short 가 full 을 줄여 쓴 말일 수 있는지다: short 의 글자가 full 에 차례로 다 있다(공백·대소문자 무시).
func abbreviates(short, full string) bool {
	rest := shops.Key(full)
	for _, letter := range shops.Key(short) {
		i := strings.IndexRune(rest, letter)
		if i < 0 {
			return false
		}
		rest = rest[i+utf8.RuneLen(letter):]
	}
	return true
}
