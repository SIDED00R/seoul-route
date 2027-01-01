package httpapi

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SIDED00R/seoul-route/backend/internal/popularplaces"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

const (
	kakaoKeywordPath = "/v2/local/search/keyword.json"
	// boostTimeout: 보조 검색 상한. 넘기면 본 검색 순서로 답한다(앱은 /places/search 를 15초에 끊는다).
	boostTimeout = 3 * time.Second
	// completionMax: 검색어를 완성해 볼 알려진 장소 수. 하나마다 카카오를 한 번 더 부른다.
	completionMax = 3
	// shopMax: 카카오가 검색어를 못 알아들었을 때 앞에 두는 상가 부분 일치 수. 나머지 자리는 카카오 결과다.
	shopMax = 5
)

// place 는 앱에 내려주는 장소 검색 결과 한 건.
type place struct {
	Name           string  `json:"name"`
	Address        string  `json:"address"`
	Category       string  `json:"category,omitempty"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	DistanceMeters int     `json:"distance_meters,omitempty"` // 검색 요청에 위치가 있을 때 그 위치에서 직선거리
}

// handlePlacesSearch 는 카카오 로컬 키워드 검색을 서비스 지역(서울·경기·인천) 사각형으로 한정해 대신 호출하고 길찾기 용도 순서로 다시 세운다
// (docs/place-search.md). latitude·longitude 는 사용자 위치이고 없어도 된다.
// 카카오 REST 키는 서버 .env 에만 두므로 앱은 이 경로를 통해서만 검색한다.
func (s *Server) handlePlacesSearch(w http.ResponseWriter, r *http.Request) {
	if s.KakaoKey == "" {
		writeError(w, http.StatusServiceUnavailable, "장소 검색 미설정")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" || utf8.RuneCountInString(query) > 100 {
		writeError(w, http.StatusBadRequest, "검색어는 1~100자로 입력하세요")
		return
	}
	at, ok := searchLocation(r.URL.Query())
	if !ok {
		writeError(w, http.StatusBadRequest, "latitude·longitude 는 둘 다 숫자여야 한다")
		return
	}
	search, failure := s.searchKakaoPlaces(r.Context(), query, at)
	switch failure {
	case kakaoBadRequest:
		writeError(w, http.StatusInternalServerError, "요청 생성 실패")
		return
	case kakaoCallFailed:
		writeError(w, http.StatusBadGateway, "장소 검색 실패")
		return
	case kakaoBadBody:
		writeError(w, http.StatusBadGateway, "장소 검색 응답 파싱 실패")
		return
	}
	search.shops = s.shopDocuments(search, at)
	writeJSON(w, http.StatusOK, map[string]any{"places": placesFromDocuments(rankPlaces(search))})
}

// searchKakaoPlaces 는 본 검색과, 순서를 보태는 보조 검색(역, 검색어를 완성한 알려진 장소)을 동시에 부른다. 본 검색이 대학의 한
// 캠퍼스 근처로 좁혀졌으면 넓혀 다시 찾는다. 보조 검색은 실패하거나 boostTimeout 안에 답하지 않으면 결과가 없는 것으로 본다.
func (s *Server) searchKakaoPlaces(ctx context.Context, query string, at searchPoint) (placeSearch, kakaoFail) {
	search := placeSearch{query: query}
	var stations <-chan kakaoKeywordResult
	if !namesStation(query) {
		stations = s.startBoostSearch(ctx, "kakao search stations", at.keywordParameters(query+"역", "SW8"))
	}
	var completions []popularplaces.Place
	if s.PopularPlaces != nil {
		completions, search.exactScore = s.PopularPlaces.Complete(query, completionMax)
	}
	results := make([]<-chan kakaoKeywordResult, len(completions))
	for i, completion := range completions {
		results[i] = s.startBoostSearch(ctx, "kakao search popular place", at.keywordParameters(completion.Name, ""))
	}
	failure := s.fetchKakao(ctx, "kakao search", kakaoKeywordPath, at.keywordParameters(query, ""), &search.main)
	if failure != kakaoOK {
		return search, failure
	}
	widened := s.startWidenedSearches(ctx, search.main, at)
	if needsStationBoost(query, search.main) {
		search.stations = (<-stations).Documents
	}
	for i, completion := range completions {
		search.completed = append(search.completed, completedSearch{Place: completion, result: <-results[i]})
	}
	var found []kakaoPlaceDocument
	for _, result := range widened {
		found = append(found, (<-result).Documents...)
	}
	search.widened = pickWidened(search.main, found, at)
	return search, kakaoOK
}

// startBoostSearch 는 보조 검색을 시작하고 결과를 받을 채널을 돌려준다. 카카오는 HTTP/1.1 이라 도중에 취소하면 연결이 닫혀 다음
// 검색이 새로 맺어야 하므로, 요청이 먼저 끝나도 취소하지 않는다.
func (s *Server) startBoostSearch(
	ctx context.Context, operation string, parameters url.Values,
) <-chan kakaoKeywordResult {
	found := make(chan kakaoKeywordResult, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), boostTimeout)
		defer cancel()
		var result kakaoKeywordResult
		s.fetchKakao(ctx, operation, kakaoKeywordPath, parameters, &result)
		found <- result
	}()
	return found
}

// shopDocuments 는 상가 이름 부분 일치를 카카오 문서 형태로 돌려준다. 카카오가 검색어를 다른 단어로 쪼개 읽었을 때만(입력 중인
// 단어) 찾는다. 넓혀 다시 찾은 곳이 있으면 줄여 쓴 학교 이름을 알아들은 것이라 이름이 검색어와 같은 상가만 남긴다.
func (s *Server) shopDocuments(search placeSearch, at searchPoint) []kakaoPlaceDocument {
	if s.Shops == nil || kakaoUnderstood(search.query, search.understandingDocuments()) {
		return nil
	}
	var documents []kakaoPlaceDocument
	for _, match := range s.Shops.Search(search.query, at.latitude, at.longitude, at.ok, shopMax) {
		if len(search.widened) > 0 && shops.Key(match.Name) != shops.Key(search.query) {
			continue
		}
		document := kakaoPlaceDocument{
			ID:          "shop:" + match.ID,
			PlaceName:   match.Name,
			RoadAddress: match.Address,
			Category:    match.Category,
			X:           strconv.FormatFloat(match.Longitude, 'f', 7, 64),
			Y:           strconv.FormatFloat(match.Latitude, 'f', 7, 64),
		}
		if at.ok {
			document.Distance = strconv.Itoa(int(math.Round(match.DistanceMeters)))
		}
		documents = append(documents, document)
	}
	return documents
}

// placesFromDocuments 는 좌표를 읽을 수 있는 문서만 응답 형태로 바꾼다.
func placesFromDocuments(documents []kakaoPlaceDocument) []place {
	places := make([]place, 0, len(documents))
	for _, document := range documents {
		longitude, errX := strconv.ParseFloat(document.X, 64)
		latitude, errY := strconv.ParseFloat(document.Y, 64)
		if errX != nil || errY != nil {
			continue
		}
		address := document.RoadAddress
		if address == "" {
			address = document.Address
		}
		distanceMeters, _ := strconv.Atoi(document.Distance)
		places = append(places, place{
			Name:           document.PlaceName,
			Address:        address,
			Category:       document.Category,
			Latitude:       latitude,
			Longitude:      longitude,
			DistanceMeters: distanceMeters,
		})
	}
	return places
}

// searchPoint 는 검색 요청의 사용자 위치다. ok 가 false 면 위치 없이 검색한다.
type searchPoint struct {
	latitude, longitude float64
	ok                  bool
}

// keywordParameters 는 서비스 지역 안에서 query 를 찾는 카카오 키워드 검색 쿼리다. categoryCode 가 비면 모든 업종에서 찾는다.
// 위치가 있으면 x(경도)·y(위도)를 더한다. 카카오 정확도순은 그때 체인·업종 검색("스타벅스"·"약국")만 가까운 곳부터 세우고
// 지역·명소 검색("강남"·"홍대")의 순서는 그대로 두며, 모든 결과에 거리를 붙인다(실측).
func (p searchPoint) keywordParameters(query, categoryCode string) url.Values {
	values := url.Values{"query": {query}, "size": {"15"}, "rect": {fmt.Sprintf("%.2f,%.2f,%.2f,%.2f",
		route.MinLongitude, route.MinLatitude, route.MaxLongitude, route.MaxLatitude)}}
	if categoryCode != "" {
		values.Set("category_group_code", categoryCode)
	}
	if p.ok {
		values.Set("x", strconv.FormatFloat(p.longitude, 'f', 7, 64))
		values.Set("y", strconv.FormatFloat(p.latitude, 'f', 7, 64))
	}
	return values
}

// searchLocation 은 latitude·longitude 쿼리를 읽는다. 둘 다 없으면 위치 없음, 하나만 있거나 숫자가 아니면 ok=false(400).
// 서비스 지역 밖 위치는 위치 없음으로 본다(검색 대상은 지역 안이고, 지역 밖에서도 검색은 된다).
func searchLocation(values url.Values) (searchPoint, bool) {
	latitudeText, longitudeText := values.Get("latitude"), values.Get("longitude")
	if latitudeText == "" && longitudeText == "" {
		return searchPoint{}, true
	}
	latitude, errLatitude := strconv.ParseFloat(latitudeText, 64)
	longitude, errLongitude := strconv.ParseFloat(longitudeText, 64)
	if errLatitude != nil || errLongitude != nil || math.IsNaN(latitude) || math.IsNaN(longitude) {
		return searchPoint{}, false
	}
	if !route.InServiceArea(latitude, longitude) {
		return searchPoint{}, true
	}
	return searchPoint{latitude: latitude, longitude: longitude, ok: true}, true
}
