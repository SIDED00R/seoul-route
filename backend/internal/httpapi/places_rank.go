package httpapi

import (
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

// placesMax: /places/search 가 돌려주는 결과 수 상한.
const placesMax = 15

// kakaoPlaceDoc 은 카카오 키워드 검색 결과 한 건 중 쓰는 필드다.
type kakaoPlaceDoc struct {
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
	Documents []kakaoPlaceDoc `json:"documents"`
}

// isRegionQuery 는 카카오가 검색어 전체를 지역 이름으로 읽었는지다. 그때 결과는 그 지역의 명소다
// ("강남" → 서울선릉과정릉·압구정로데오거리 …, 강남역은 15위 안에 없음).
func isRegionQuery(result kakaoKeywordResult) bool {
	return result.Meta.SameName.Keyword == "" && result.Meta.SameName.SelectedRegion != ""
}

// needsStationBoost 는 이름이 "<query>역" 인 역을 맨 위로 올릴지다: 지역 이름 검색이거나, 1위 이름이 query 로 시작하지 않을 때
// ("선릉" → 1위 서울선릉과정릉). 1위가 query 로 시작하면 카카오 순서를 둔다("강남구청" → 강남구청).
// query 가 이미 "역" 으로 끝나면 카카오가 역을 찾으므로 올리지 않는다.
func needsStationBoost(query string, main kakaoKeywordResult) bool {
	if strings.HasSuffix(query, "역") {
		return false
	}
	return isRegionQuery(main) || len(main.Documents) == 0 || !strings.HasPrefix(main.Documents[0].PlaceName, query)
}

// kakaoUnderstood 는 카카오 결과 중 이름이나 업종 경로가 query 를 그대로 품은 곳이 있는지다(공백·대소문자 무시).
// 없으면 카카오가 query 를 다른 단어로 쪼개 읽은 것이다("무교동북" → 무교동의 "동북보험대리점", "스타벅" → 0건).
func kakaoUnderstood(query string, docs []kakaoPlaceDoc) bool {
	key := shops.Key(query)
	for _, doc := range docs {
		if strings.Contains(shops.Key(doc.PlaceName), key) || strings.Contains(shops.Key(doc.CategoryPath), key) {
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

// rankPlaces 는 카카오 결과를 길찾기 용도 순서로 합친다. 순서: 이름이 "<q>역" 인 역(needsStationBoost 일 때)
// → 지역 이름 검색이면 "<q>" 로 시작하는 역 → 상가 부분 일치(shopDocs, 핸들러가 kakaoUnderstood 가 거짓일 때만
// 채운다) → 카카오 정확도순.
// 같은 장소(카카오 id)는 한 번만, 지하철역(SW8)은 역 이름마다 처음 것 하나만 둔다("강남역 2호선"·"강남역 신분당선" → 앞의 것).
// 경로 탐색은 "…역" 이름을 같은 부모역으로 앵커링하므로 노선별 항목은 같은 출발·도착이 된다.
func rankPlaces(query string, main kakaoKeywordResult, stations, shopDocs []kakaoPlaceDoc) []kakaoPlaceDoc {
	out := make([]kakaoPlaceDoc, 0, placesMax)
	seenID, seenStation := map[string]bool{}, map[string]bool{}
	add := func(doc kakaoPlaceDoc) {
		if (doc.ID != "" && seenID[doc.ID]) || (doc.CategoryCode == "SW8" && seenStation[stationBase(doc.PlaceName)]) {
			return
		}
		seenID[doc.ID] = true
		if doc.CategoryCode == "SW8" {
			seenStation[stationBase(doc.PlaceName)] = true
		}
		out = append(out, doc)
	}
	if needsStationBoost(query, main) {
		for _, doc := range stations {
			if stationBase(doc.PlaceName) == query+"역" {
				add(doc)
			}
		}
		if isRegionQuery(main) {
			for _, doc := range stations {
				if strings.HasPrefix(stationBase(doc.PlaceName), query) {
					add(doc)
				}
			}
		}
	}
	for _, doc := range shopDocs {
		add(doc)
	}
	for _, doc := range main.Documents {
		add(doc)
	}
	if len(out) > placesMax {
		out = out[:placesMax]
	}
	return out
}
