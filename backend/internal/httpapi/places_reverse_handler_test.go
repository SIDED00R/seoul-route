package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	kakaoWithName = `{"documents":[{"road_address":{"building_name":"가나아파트 105동","address_name":"서울 가나구 가나로 1"}}]}`
	kakaoNoName   = `{"documents":[{"road_address":{"building_name":"","address_name":"서울 가나구 가나로 1"}}]}`
	seoulStation  = "/places/reverse?latitude=37.5547&longitude=126.9707"
)

type reverseFallbackCase struct {
	name, body, wantName, wantAddress string
}

var reverseFallbackCases = []reverseFallbackCase{
	{"missing_road_address_uses_jibun_address",
		`{"documents":[{"road_address":null,"address":{"address_name":"서울 중구 남대문로5가 73"}}]}`,
		"서울 중구 남대문로5가 73", "서울 중구 남대문로5가 73"},
	{"no_documents_return_empty_name_and_address", `{"documents":[]}`, "", ""},
}

func TestHandlePlacesReverse(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")
	discard := slog.New(slog.DiscardHandler)

	t.Run("kakao_building_name_and_road_address_returned", func(t *testing.T) {
		checkReverseKakaoBuildingNameAndRoadAddressReturned(t, base, token, discard)
	})
	// 카카오는 건물 이름이 빈 좌표가 흔하다. 이름은 건물 이름 > 도로명 주소 > 지번 주소 순이다.
	for _, testCase := range reverseFallbackCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkReverseFallback(t, base, token, discard, testCase)
		})
	}
	// 카카오 건물 이름은 단지 대표 동이다. 반경 안 같은 단지의 가장 가까운 VWorld 동으로 바꾸고, 주소는 카카오 그대로다.
	// 이름이 다른 건물(카카오 자체 이름)은 카카오 이름을 두고, 카카오 이름이 없을 때만 VWorld 이름을 쓴다.
	for _, testCase := range buildReverseBuildingCases() {
		t.Run(testCase.name, func(t *testing.T) {
			checkReverseBuilding(t, base, token, discard, testCase)
		})
	}

	// 즐겨찾기 50m 안이면 즐겨찾기 장소 이름이 건물 이름보다 앞선다. 남의 즐겨찾기는 보지 않는다.
	handler, other := newReverseFavoriteHandler(t, base, pool, token, discard)
	for _, testCase := range buildReverseFavoriteCases(token, other) {
		t.Run(testCase.name, func(t *testing.T) {
			checkReverseFavorite(t, handler, testCase)
		})
	}
}

// newKakaoOnlyRouter 는 VWorld 없이 카카오 대역만 쓰는 라우터를 만든다.
func newKakaoOnlyRouter(t *testing.T, base *Server, body string, log *slog.Logger) http.Handler {
	server := freshServer(base)
	server.KakaoKey, server.KakaoBase, server.Log = "k", fixedServer(t, body, nil), log
	return server.Router()
}

func checkReverseKakaoBuildingNameAndRoadAddressReturned(
	t *testing.T, base *Server, token string, discard *slog.Logger,
) {
	handler := newKakaoOnlyRouter(t, base,
		`{"documents":[{"road_address":{"building_name":"서울역","address_name":"서울 중구 세종대로 2"},
			"address":{"address_name":"서울 중구 남대문로5가 73"}}]}`, discard)
	recorder, out := do(t, handler, http.MethodGet, seoulStation, "", token)
	if recorder.Code != http.StatusOK || out["name"] != "서울역" || out["address"] != "서울 중구 세종대로 2" {
		t.Fatalf("code=%d body=%v, want 서울역 / 서울 중구 세종대로 2", recorder.Code, out)
	}
}

func checkReverseFallback(
	t *testing.T, base *Server, token string, discard *slog.Logger, testCase reverseFallbackCase,
) {
	recorder, out := do(t, newKakaoOnlyRouter(t, base, testCase.body, discard),
		http.MethodGet, seoulStation, "", token)
	if recorder.Code != http.StatusOK || out["name"] != testCase.wantName || out["address"] != testCase.wantAddress {
		t.Fatalf("code=%d body=%v, want name=%q address=%q", recorder.Code, out, testCase.wantName, testCase.wantAddress)
	}
}

type reverseBuildingCase struct {
	name, kakao, vworld, want string
}

func buildReverseBuildingCases() []reverseBuildingCase {
	house := buildingFeature("", "", buildingLatitude, buildingLongitude+0.00012, 0.00005)               // 서쪽 벽까지 약 6m
	complexShop := buildingFeature("가나아파트", "상가동", buildingLatitude, buildingLongitude-0.00018, 0.00005) // 동쪽 벽까지 약 11m
	return []reverseBuildingCase{
		{"other_complex_name_keeps_kakao_name", kakaoWithName,
			vworldOK(buildingFeature("가나종합단지", "전시동", buildingLatitude, buildingLongitude, 0.0003)), "가나아파트 105동"},
		{"same_complex_without_dong_keeps_kakao_name", kakaoWithName,
			vworldOK(buildingFeature("가나아파트", "", buildingLatitude, buildingLongitude, 0.0003)), "가나아파트 105동"},
		{"no_kakao_name_uses_vworld_building_and_dong", kakaoNoName,
			vworldOK(buildingFeature("가나종합단지", "전시동", buildingLatitude, buildingLongitude, 0.0003)), "가나종합단지 전시동"},
		{"no_names_anywhere_uses_address", kakaoNoName, vworldOK(), "서울 가나구 가나로 1"},
		// 단지 가장자리: 가장 가까운 건물은 단지 밖 이름 없는 집(약 6m), 같은 단지 상가동은 약 11m
		{"unnamed_nearest_house_still_picks_same_complex_dong", kakaoWithName, vworldOK(house, complexShop),
			"가나아파트 상가동"},
		{"nearer_other_complex_dong_still_picks_same_complex_dong", kakaoWithName,
			vworldOK(buildingFeature("다라아파트", "201동", buildingLatitude, buildingLongitude+0.00012, 0.00005), complexShop),
			"가나아파트 상가동"},
		// 카카오 이름이 없으면 가장 가까운 건물만 보고, 그 건물에 건물명이 없으면(상세 건물명 "1동" 만 있어도) 주소를 쓴다.
		{"no_kakao_name_nearest_without_building_name_uses_address", kakaoNoName,
			vworldOK(buildingFeature("", "1동", buildingLatitude, buildingLongitude+0.00012, 0.00005), complexShop),
			"서울 가나구 가나로 1"},
	}
}

func checkReverseBuilding(
	t *testing.T, base *Server, token string, discard *slog.Logger, testCase reverseBuildingCase,
) {
	handler := reverseRouter(base, fixedServer(t, testCase.kakao, nil), fixedServer(t, testCase.vworld, nil), discard)
	path := fmt.Sprintf("/places/reverse?latitude=%f&longitude=%f", buildingLatitude, buildingLongitude)
	recorder, out := do(t, handler, http.MethodGet, path, "", token)
	if recorder.Code != http.StatusOK || out["name"] != testCase.want || out["address"] != "서울 가나구 가나로 1" {
		t.Fatalf("code=%d body=%v, want name %q", recorder.Code, out, testCase.want)
	}
}

func newReverseFavoriteHandler(
	t *testing.T, base *Server, pool *pgxpool.Pool, token string, discard *slog.Logger,
) (handler http.Handler, other string) {
	handler = reverseRouter(base, fixedServer(t, kakaoWithName, nil),
		fixedServer(t, vworldOK(buildingFeature("가나아파트", "101동", buildingLatitude, buildingLongitude, 0.0003)), nil), discard)
	other, _ = login(t, base.Router(), pool, "-other")
	// 즐겨찾기는 요청점에서 북쪽으로 위도 0.0004°(약 44m)
	createFavorite(t, handler, token, fmt.Sprintf(
		`{"kind":"home","label":"집","place":{"name":"가나아파트 102동","latitude":%f,"longitude":%f}}`,
		buildingLatitude+0.0004, buildingLongitude))
	return handler, other
}

type reverseFavoriteCase struct {
	name, token string
	latitude    float64
	want        string
}

func buildReverseFavoriteCases(token, other string) []reverseFavoriteCase {
	return []reverseFavoriteCase{
		{"favorite_at_44m_names_favorite", token, buildingLatitude, "가나아파트 102동"},
		{"favorite_at_55m_names_building", token, buildingLatitude - 0.0001, "가나아파트 101동"},
		{"other_users_favorite_ignored", other, buildingLatitude, "가나아파트 101동"},
	}
}

func checkReverseFavorite(t *testing.T, handler http.Handler, testCase reverseFavoriteCase) {
	path := fmt.Sprintf("/places/reverse?latitude=%f&longitude=%f", testCase.latitude, buildingLongitude)
	recorder, out := do(t, handler, http.MethodGet, path, "", testCase.token)
	if recorder.Code != http.StatusOK || out["name"] != testCase.want || out["address"] != "서울 가나구 가나로 1" {
		t.Fatalf("code=%d body=%v, want name %q", recorder.Code, out, testCase.want)
	}
}
