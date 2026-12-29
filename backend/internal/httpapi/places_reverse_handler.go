package httpapi

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

// favoriteNearRadiusMeters: 현재 위치를 즐겨찾기 장소로 부르는 거리 상한(m). 아파트 동 즐겨찾기(카카오 장소 좌표)와 그 동
// 안에서 받은 현재 위치 사이 거리를 덮는 값이다(실측). 이웃 건물도 이 안에 들 수 있다.
// 즐겨찾기 건물 안에서 다른 이름이 나오면 늘리고, 이웃 건물에서 즐겨찾기 이름이 나오면 줄인다.
const favoriteNearRadiusMeters = 50

// handlePlacesReverse 는 좌표를 이름·주소로 바꿔 준다. 앱의 "현재 위치" 출발지 표시에 쓴다.
// 이름은 findPlaceName 이 정하고 없으면 주소를 쓴다. 주소는 카카오 좌표→주소다.
// 좌표는 요청 경로가 아니라 쿼리로 받으므로 접근 로그에 남지 않는다.
func (s *Server) handlePlacesReverse(w http.ResponseWriter, r *http.Request) {
	if s.KakaoKey == "" {
		writeError(w, http.StatusServiceUnavailable, "장소 검색 미설정")
		return
	}
	latitude, errLatitude := strconv.ParseFloat(r.URL.Query().Get("latitude"), 64)
	longitude, errLongitude := strconv.ParseFloat(r.URL.Query().Get("longitude"), 64)
	// NaN 은 어떤 비교에도 false 라 범위 검사를 그냥 지나간다(무한대는 범위 검사에 걸린다).
	if errLatitude != nil || errLongitude != nil || math.IsNaN(latitude) || math.IsNaN(longitude) ||
		latitude < route.MinLatitude || latitude > route.MaxLatitude ||
		longitude < route.MinLongitude || longitude > route.MaxLongitude {
		writeError(w, http.StatusBadRequest, "서울·경기·인천 안의 latitude·longitude 가 필요하다")
		return
	}
	parameters := url.Values{
		"x": {strconv.FormatFloat(longitude, 'f', 7, 64)},
		"y": {strconv.FormatFloat(latitude, 'f', 7, 64)},
	}
	var out kakaoAddressResult
	switch s.fetchKakao(r.Context(), "kakao coord2address", "/v2/local/geo/coord2address.json", parameters, &out) {
	case kakaoBadRequest:
		writeError(w, http.StatusInternalServerError, "요청 생성 실패")
		return
	case kakaoCallFailed:
		writeError(w, http.StatusBadGateway, "주소 조회 실패")
		return
	case kakaoBadBody:
		writeError(w, http.StatusBadGateway, "주소 응답 파싱 실패")
		return
	}
	name, address := out.first()
	name = s.findPlaceName(r.Context(), name, latitude, longitude)
	// 건물 이름은 도로명주소 대장에 있는 좌표에만 있다. 없으면 주소를 이름으로 쓴다.
	if name == "" {
		name = address
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "address": address})
}

// kakaoAddressResult 는 카카오 좌표→주소 응답에서 쓰는 필드.
type kakaoAddressResult struct {
	Documents []struct {
		RoadAddress *struct {
			BuildingName string `json:"building_name"`
			AddressName  string `json:"address_name"`
		} `json:"road_address"`
		Address *struct {
			AddressName string `json:"address_name"`
		} `json:"address"`
	} `json:"documents"`
}

// first 는 첫 문서의 건물 이름과 주소(도로명주소, 없으면 지번주소)다.
func (k kakaoAddressResult) first() (name, address string) {
	if len(k.Documents) == 0 {
		return "", ""
	}
	document := k.Documents[0]
	if document.RoadAddress != nil {
		name, address = document.RoadAddress.BuildingName, document.RoadAddress.AddressName
	}
	if address == "" && document.Address != nil {
		address = document.Address.AddressName
	}
	return name, address
}

// findPlaceName 은 좌표의 이름을 즐겨찾기, 카카오 건물 이름 kakaoName, 가장 가까운 VWorld 건물 이름 순으로 고른다. 없으면 빈 문자열.
// 카카오 이름은 좌표가 건물 윤곽 밖(건물 사이·단지 가장자리)이면 지번 필지의 대표 건물이라, 아파트 단지에서는 대표 동이
// 나온다. 그래서 같은 단지의 가장 가까운 VWorld 동으로 바꿔 끼운다(sameComplexDong).
func (s *Server) findPlaceName(ctx context.Context, kakaoName string, latitude, longitude float64) string {
	if favorite := s.findFavoriteNear(ctx, userIDFrom(ctx), latitude, longitude); favorite != "" {
		return favorite
	}
	buildings := s.fetchBuildingsNear(ctx, latitude, longitude)
	if len(buildings) == 0 {
		return kakaoName
	}
	if kakaoName == "" {
		// 가장 가까운 건물에 건물명이 없으면(상세 건물명만 있는 "1동" 포함) 호출한 쪽이 주소를 쓴다.
		if buildings[0].name != "" {
			return strings.TrimSpace(buildings[0].name + " " + buildings[0].detail)
		}
		return ""
	}
	if building, ok := sameComplexDong(kakaoName, buildings); ok {
		return building.name + " " + building.detail
	}
	// 그 밖에는 카카오 이름을 둔다(같은 건물이 카카오 "코엑스", VWorld "ASEM 및 한국종합무역센타단지 컨벤션센터").
	return kakaoName
}

// findFavoriteNear 는 사용자 즐겨찾기 중 favoriteNearRadiusMeters 안에서 가장 가까운 곳의 장소 이름을 돌려준다.
// 없거나 조회에 실패하면 빈 문자열(이름은 건물·주소로 대신한다).
func (s *Server) findFavoriteNear(ctx context.Context, userID string, latitude, longitude float64) string {
	rows, err := s.DB.Query(ctx, `SELECT place_name, lat, lon FROM favorite_places WHERE user_id = $1`, userID)
	if err != nil {
		s.Log.Error("favorite near query", "err", err)
		return ""
	}
	defer rows.Close()
	name, bestMeters := "", float64(favoriteNearRadiusMeters)
	for rows.Next() {
		var favoriteName string
		var favoriteLatitude, favoriteLongitude float64
		if err := rows.Scan(&favoriteName, &favoriteLatitude, &favoriteLongitude); err != nil {
			s.Log.Error("favorite near scan", "err", err)
			return ""
		}
		if meters := geo.DistanceMeters(latitude, longitude, favoriteLatitude, favoriteLongitude); meters <= bestMeters {
			name, bestMeters = favoriteName, meters
		}
	}
	if err := rows.Err(); err != nil {
		s.Log.Error("favorite near rows", "err", err)
		return ""
	}
	return name
}

// sameComplexDong 은 가까운 순 건물 중 카카오 이름("가나아파트 105동")이 그 건물명으로 시작하고(같은 단지) 상세
// 건물명이 있는 첫 건물이다. 가장 가까운 건물이 단지 밖 이름 없는 집이어도 반경 안 같은 단지 동을 고른다.
func sameComplexDong(kakaoName string, near []nearBuilding) (nearBuilding, bool) {
	for _, building := range near {
		if building.name != "" && building.detail != "" && strings.HasPrefix(kakaoName, building.name) {
			return building, true
		}
	}
	return nearBuilding{}, false
}
