package httpapi

import (
	"slices"
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/popularplaces"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

const (
	// placesMax: /places/search 가 돌려주는 결과 수 상한.
	placesMax = 15
	// leadingFillMax: 카카오가 덜 친 검색어를 못 찾았을 때 가장 유력한 이름으로 다시 검색한 결과에서 채우는 수.
	leadingFillMax = 7
	// mainTopCount: 검색어 자체가 더 알려진 이름일 때 완성한 장소보다 앞에 두는 카카오 결과 수.
	mainTopCount = 3
)

// kakaoPlaceDocument 는 카카오 키워드 검색 결과 한 건 중 쓰는 필드다.
type kakaoPlaceDocument struct {
	ID           string `json:"id"`
	PlaceName    string `json:"place_name"`
	RoadAddress  string `json:"road_address_name"`
	Address      string `json:"address_name"`
	Category     string `json:"category_group_name"`
	CategoryCode string `json:"category_group_code"`
	CategoryPath string `json:"category_name"` // "음식점 > 카페 > 커피전문점 > 스타벅스"
	Distance     string `json:"distance"`      // 요청에 x·y 가 있을 때만(m)
	X            string `json:"x"`
	Y            string `json:"y"`
}

// kakaoKeywordResult 는 카카오 키워드 검색 응답이다. same_name 은 카카오가 검색어에서 읽어 낸 지역이다
// ("강남" → keyword "", selected_region "서울 강남구").
type kakaoKeywordResult struct {
	Meta struct {
		SameName struct {
			Keyword        string `json:"keyword"`
			SelectedRegion string `json:"selected_region"`
		} `json:"same_name"`
	} `json:"meta"`
	Documents []kakaoPlaceDocument `json:"documents"`
}

// isRegionQuery 는 카카오가 검색어 전체를 지역 이름으로 읽었는지다. 그때 결과는 그 지역의 명소이고
// 이름이 같은 역은 15위 안에 없다("강남", 실측).
func isRegionQuery(result kakaoKeywordResult) bool {
	return result.Meta.SameName.Keyword == "" && result.Meta.SameName.SelectedRegion != ""
}

// needsStationBoost 는 이름이 "<query>역" 인 역을 맨 위로 올릴지다: 지역 이름 검색이거나, 결과가 없거나, 1위 이름이 query 로
// 시작하지 않을 때("선릉" → 1위 서울선릉과정릉, 실측). 1위가 query 로 시작하면 카카오 순서를 둔다("강남구청" → 강남구청).
func needsStationBoost(query string, main kakaoKeywordResult) bool {
	if namesStation(query) {
		return false
	}
	return isRegionQuery(main) || len(main.Documents) == 0 || !strings.HasPrefix(main.Documents[0].PlaceName, query)
}

// namesStation 은 query 가 역 이름을 다 친 것인지다. 그때는 카카오가 역을 찾으므로 역 검색을 따로 하지 않는다.
func namesStation(query string) bool {
	return strings.HasSuffix(query, "역")
}

// kakaoUnderstood 는 카카오 결과 중 이름이나 업종 경로가 query 를 그대로 품은 곳이 있는지다(공백·대소문자 무시).
// 없으면 카카오가 query 를 다른 단어로 쪼개 읽은 것이다("무교동북" → 무교동의 "동북보험대리점", "스타벅" → 0건, 실측).
func kakaoUnderstood(query string, documents []kakaoPlaceDocument) bool {
	key := shops.Key(query)
	for _, document := range documents {
		if strings.Contains(shops.Key(document.PlaceName), key) || strings.Contains(shops.Key(document.CategoryPath), key) {
			return true
		}
	}
	return false
}

// stationBase 는 카카오 지하철역 이름에서 노선을 뗀 역 이름이다("강남역 2호선" → "강남역").
func stationBase(name string) string {
	if i := strings.IndexByte(name, ' '); i >= 0 {
		return name[:i]
	}
	return name
}

// matchesWordStart 는 이름이나 업종 경로의 어느 단어가 query 로 시작하는 곳이 있는지다. 없으면 카카오 결과는 query 를 다른 말의
// 끝부분에서 찾은 것이다("타임스" → 코리아타임스, 실측).
func matchesWordStart(query string, documents []kakaoPlaceDocument) bool {
	key := shops.Key(query)
	for _, document := range documents {
		for _, text := range []string{document.PlaceName, document.CategoryPath} {
			words := strings.Fields(text)
			for i := range words {
				if strings.HasPrefix(shops.Key(strings.Join(words[i:], "")), key) {
					return true
				}
			}
		}
	}
	return false
}

// completedSearch 는 입력 중인 검색어를 알려진 장소 이름으로 완성해 다시 검색한 결과다.
type completedSearch struct {
	popularplaces.Place
	result kakaoKeywordResult
}

// target 은 결과에서 완성한 이름의 장소다. 이름이 같은 곳이 없으면 카카오가 정식 이름으로 찾아 준 1위다("서울대병원" →
// 서울대학교병원). 지역 이름의 1위는 그 지역의 명소라 쓰지 않는다.
func (c completedSearch) target() (kakaoPlaceDocument, bool) {
	key := shops.Key(c.Name)
	for _, document := range c.result.Documents {
		if shops.Key(document.PlaceName) == key {
			return document, true
		}
	}
	if len(c.result.Documents) == 0 || isRegionQuery(c.result) {
		return kakaoPlaceDocument{}, false
	}
	return c.result.Documents[0], true
}

// placeSearch 는 검색어 하나로 모은 결과다.
type placeSearch struct {
	query      string
	main       kakaoKeywordResult
	stations   []kakaoPlaceDocument
	completed  []completedSearch // 인지도 점수가 높은 순
	exactScore int               // 검색어 자체가 알려진 장소 이름일 때 그 점수
	widened    []kakaoPlaceDocument
	shops      []kakaoPlaceDocument
}

// understandingDocuments 는 카카오가 검색어를 알아들었는지 볼 결과다. "<검색어>역" 이 있으면 다 친 이름인데, 본 검색 15위 안에는
// 그 역이 없을 수 있어("고속터미널" → 여러 도시의 터미널, 실측) 역 검색 결과도 함께 본다. 지역 이름이면 카카오 결과가 그 지역의
// 명소뿐이라 역이 있어도 이름이 맞는 상가를 더 찾는다.
func (s placeSearch) understandingDocuments() []kakaoPlaceDocument {
	if isRegionQuery(s.main) {
		return s.main.Documents
	}
	return slices.Concat(s.main.Documents, boostedStations(s))
}

// placeList 는 같은 장소(카카오 id)를 한 번만, 지하철역(SW8)은 역 이름마다 처음 것 하나만 담는다("강남역 2호선"·"강남역
// 신분당선" → 앞의 것). 경로 탐색은 "…역" 이름을 같은 부모역으로 앵커링하므로 노선별 항목은 같은 출발·도착이 된다.
type placeList struct {
	documents   []kakaoPlaceDocument
	seenID      map[string]bool
	seenStation map[string]bool
}

func (l *placeList) add(documents ...kakaoPlaceDocument) {
	for _, document := range documents {
		isStation := document.CategoryCode == "SW8"
		if (document.ID != "" && l.seenID[document.ID]) || (isStation && l.seenStation[stationBase(document.PlaceName)]) {
			continue
		}
		l.seenID[document.ID] = true
		if isStation {
			l.seenStation[stationBase(document.PlaceName)] = true
		}
		l.documents = append(l.documents, document)
	}
}

// addShops 는 앞에 담은 카카오 결과에 없는 상가를 담는다. 상가끼리는 이름이 같아도 서로 다른 가게다("김밥천국").
func (l *placeList) addShops(shopDocuments []kakaoPlaceDocument) {
	listed := map[string]bool{}
	for _, document := range l.documents {
		listed[branchKey(document.PlaceName)] = true
	}
	for _, document := range shopDocuments {
		if !listed[branchKey(document.PlaceName)] {
			l.add(document)
		}
	}
}

// branchKey 는 카카오와 상가 자료의 지점 이름을 맞춘다. 상가 자료에는 끝의 "점" 이 없는 상호가 있다("스타벅스 강남대로점"·
// "스타벅스 강남대로").
func branchKey(name string) string {
	return strings.TrimSuffix(shops.Key(name), "점")
}

func (l *placeList) addTargets(completed []completedSearch) {
	for _, completion := range completed {
		if document, ok := completion.target(); ok {
			l.add(document)
		}
	}
}

// rankPlaces 는 모은 결과를 길찾기 용도 순서로 합친다(docs/place-search.md 의 순서 규칙).
func rankPlaces(search placeSearch) []kakaoPlaceDocument {
	list := &placeList{seenID: map[string]bool{}, seenStation: map[string]bool{}}
	list.add(boostedStations(search)...)
	main := insertWidened(search)
	leading, following := splitCompleted(search)
	list.addTargets(leading)
	// 가장 유력한 이름이 지역 이름이면 다 쳤을 때 나올 그 지역의 명소로 채운다.
	isPartial := len(main) < leadingFillMax || !matchesWordStart(search.query, search.understandingDocuments())
	if len(leading) > 0 && isPartial {
		documents := leading[0].result.Documents
		list.add(documents[:min(leadingFillMax, len(documents))]...)
	}
	list.addShops(search.shops)
	topCount := min(mainTopCount, len(main))
	list.add(main[:topCount]...)
	list.addTargets(following)
	list.add(main[topCount:]...)
	return list.documents[:min(placesMax, len(list.documents))]
}

// splitCompleted 는 완성한 장소를 카카오 결과보다 앞에 둘 것과 카카오 상위 결과 뒤에 둘 것으로 나눈다. 검색어 자체보다 잘 알려진
// 곳이 앞이고, 검색어가 이미 1위 이름과 같으면("강남구청") 다 친 이름이므로 모두 뒤다. 검색어가 1위의 업종 이름이면 가까운 곳을
// 찾는 검색이다. 업종("은행" → 신한은행)이면 모두 빼고, 상표("타임" → 타임 롯데백화점본점)면 더 알려진 곳만 앞에 둔다.
func splitCompleted(search placeSearch) (leading, following []completedSearch) {
	count := 0
	for count < len(search.completed) && search.completed[count].Score > search.exactScore {
		count++
	}
	leading, following = search.completed[:count], search.completed[count:]
	if len(search.main.Documents) == 0 {
		return leading, following
	}
	first, key := search.main.Documents[0], shops.Key(search.query)
	switch {
	case shops.Key(first.PlaceName) == key:
		return nil, search.completed
	case !hasCategory(first.CategoryPath, key):
		return leading, following
	case strings.HasPrefix(strings.ToLower(first.PlaceName), strings.ToLower(search.query)+" "):
		return leading, nil
	default:
		return nil, nil
	}
}

// hasCategory 는 카카오 업종 경로에 이름이 key 인 업종이 있는지다. 한 단계에 업종이 쉼표로 묶여 온다("가정,생활 > 백화점").
func hasCategory(path, key string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(path, func(r rune) bool { return r == '>' || r == ',' }),
		func(category string) bool { return shops.Key(category) == key })
}

// boostedStations 는 맨 위로 올릴 역이다: 이름이 "<검색어>역" 인 역, 검색어가 지역 이름이면 이어서 검색어로 시작하는 역.
func boostedStations(search placeSearch) []kakaoPlaceDocument {
	var exact, prefixed []kakaoPlaceDocument
	for _, document := range search.stations {
		switch base := stationBase(document.PlaceName); {
		case base == search.query+"역":
			exact = append(exact, document)
		case isRegionQuery(search.main) && strings.HasPrefix(base, search.query):
			prefixed = append(prefixed, document)
		}
	}
	return append(exact, prefixed...)
}
