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

	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

// stationTimeout: 역 검색(보조 호출) 상한. 카카오 키워드 검색 응답은 보통 0.2초 안이다(실측). 넘기면 본 검색 순서로
// 답한다(앱은 /places/search 를 15초에 끊는다).
const stationTimeout = 3 * time.Second

// shopMax: 카카오가 검색어를 못 알아들었을 때 앞에 두는 상가 부분 일치 수. 나머지 자리는 카카오 결과다.
const shopMax = 5

// Place 는 앱에 내려주는 장소 검색 결과 한 건.
type Place struct {
	Name           string  `json:"name"`
	Address        string  `json:"address"`
	Category       string  `json:"category,omitempty"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	DistanceMeters int     `json:"distance_meters,omitempty"` // 검색 요청에 위치가 있을 때 그 위치에서 직선거리
}

// handlePlacesSearch 는 카카오 로컬 키워드 검색을 서울 bbox 로 한정해 대신 호출하고 길찾기 용도 순서로 다시 세운다
// (rankPlaces). latitude·longitude(선택)는 사용자 위치로 카카오에 x·y 로 넘긴다: 카카오 정확도순은 그때 체인·업종 검색
// ("스타벅스"·"약국")을 가까운 곳부터 세우고(지역·명소 검색 "강남"·"홍대" 순서는 그대로, 실측) 거리를 붙인다.
// 카카오 REST 키는 서버 .env 에만 두므로 앱은 이 경로를 통해서만 검색한다.
func (s *Server) handlePlacesSearch(w http.ResponseWriter, r *http.Request) {
	if s.KakaoKey == "" {
		writeError(w, http.StatusServiceUnavailable, "장소 검색 미설정")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" || utf8.RuneCountInString(query) > 100 {
		writeError(w, http.StatusBadRequest, "query 는 1~100자")
		return
	}
	at, ok := searchLocation(r.URL.Query())
	if !ok {
		writeError(w, http.StatusBadRequest, "latitude·longitude 는 둘 다 숫자여야 한다")
		return
	}
	rectangle := fmt.Sprintf("%.2f,%.2f,%.2f,%.2f",
		route.MinLongitude, route.MinLatitude, route.MaxLongitude, route.MaxLatitude)
	var main kakaoKeywordResult
	switch s.kakaoGet(r.Context(), "kakao search", "/v2/local/search/keyword.json",
		at.with(url.Values{"query": {query}, "size": {"15"}, "rect": {rectangle}}), &main) {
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
	// 역 검색은 순서만 보탠다. 실패하거나 stationTimeout 안에 답하지 않으면 없는 셈 치고 카카오 순서로 답한다.
	var stations kakaoKeywordResult
	if needsStationBoost(query, main) {
		ctx, cancel := context.WithTimeout(r.Context(), stationTimeout)
		parameters := url.Values{"query": {query + "역"}, "category_group_code": {"SW8"}, "size": {"15"}, "rect": {rectangle}}
		s.kakaoGet(ctx, "kakao search stations", "/v2/local/search/keyword.json", at.with(parameters), &stations)
		cancel()
	}
	documents := rankPlaces(query, main, stations.Documents, s.shopDocuments(query, at, main))
	writeJSON(w, http.StatusOK, map[string]any{"places": placesFromDocuments(documents)})
}

// shopDocuments 는 상가 이름 부분 일치를 카카오 문서 형태로 돌려준다. 카카오가 검색어를 다른 단어로 쪼개 읽었을 때만(입력 중인
// 단어) 찾는다.
func (s *Server) shopDocuments(query string, at searchPoint, main kakaoKeywordResult) []kakaoPlaceDocument {
	if s.Shops == nil || kakaoUnderstood(query, main.Documents) {
		return nil
	}
	var documents []kakaoPlaceDocument
	for _, match := range s.Shops.Search(query, at.latitude, at.longitude, at.ok, shopMax) {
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
func placesFromDocuments(documents []kakaoPlaceDocument) []Place {
	places := make([]Place, 0, len(documents))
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
		distance, _ := strconv.Atoi(document.Distance)
		places = append(places, Place{
			Name:           document.PlaceName,
			Address:        address,
			Category:       document.Category,
			Latitude:       latitude,
			Longitude:      longitude,
			DistanceMeters: distance,
		})
	}
	return places
}

// searchPoint 는 검색 요청의 사용자 위치다. ok 가 false 면 위치 없이 검색한다.
type searchPoint struct {
	latitude, longitude float64
	ok                  bool
}

// with 는 위치가 있으면 카카오 요청에 x(경도)·y(위도)를 더한다.
func (p searchPoint) with(values url.Values) url.Values {
	if p.ok {
		values.Set("x", strconv.FormatFloat(p.longitude, 'f', 7, 64))
		values.Set("y", strconv.FormatFloat(p.latitude, 'f', 7, 64))
	}
	return values
}

// searchLocation 은 latitude·longitude 쿼리를 읽는다. 둘 다 없으면 위치 없음, 하나만 있거나 숫자가 아니면 ok=false(400).
// 서울 bbox 밖 위치는 위치 없음으로 본다(검색 대상은 bbox 안이고, 서울 밖에서도 검색은 된다).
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
	if latitude < route.MinLatitude || latitude > route.MaxLatitude || longitude < route.MinLongitude ||
		longitude > route.MaxLongitude {
		return searchPoint{}, true
	}
	return searchPoint{latitude: latitude, longitude: longitude, ok: true}, true
}
