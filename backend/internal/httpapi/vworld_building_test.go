package httpapi

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// 서울 위도에서 경도 0.0001° ≈ 8.8m, 위도 0.0001° ≈ 11.1m.
const buildingLatitude, buildingLongitude = 37.5000, 127.0000

// buildingFeature 는 (lat, lon) 을 가운데로 한 변 2*half(도) 정사각형 건물 하나의 GeoJSON feature 다.
func buildingFeature(name, detail string, latitude, longitude, half float64) string {
	ring := fmt.Sprintf("[[%[1]f,%[3]f],[%[2]f,%[3]f],[%[2]f,%[4]f],[%[1]f,%[4]f],[%[1]f,%[3]f]]",
		longitude-half, longitude+half, latitude-half, latitude+half)
	return fmt.Sprintf(`{"type":"Feature","geometry":{"type":"MultiPolygon","coordinates":[[%s]]},`+
		`"properties":{"buld_nm":%q,"buld_nm_dc":%q,"rd_nm":"가나로","buld_no":"1"}}`, ring, name, detail)
}

func vworldOK(features ...string) string {
	return `{"response":{"status":"OK","result":{"featureCollection":{"type":"FeatureCollection","features":[` +
		strings.Join(features, ",") + `]}}}}`
}

// reverseRouter 는 카카오·VWorld 대역 주소로 /places/reverse 를 받는 라우터다. VWorld 키는 "secretkey" 다.
func reverseRouter(base *Server, kakaoURL, vworldURL string, log *slog.Logger) http.Handler {
	server := freshServer(base)
	server.KakaoKey, server.KakaoBase = "k", kakaoURL
	server.VWorldKey, server.VWorldBase, server.Log = "secretkey", vworldURL, log
	return server.Router()
}

// buildingsNear 는 /places/reverse 로 확인한다. 카카오 건물 이름이 없으면 가장 가까운 VWorld 건물의 이름(없으면 주소)이
// 응답 이름이 되므로, 그 이름으로 가까운 순서와 건물 읽기를 본다.
func TestBuildingsNear(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")
	discard := slog.New(slog.DiscardHandler)
	for _, testCase := range buildBuildingsNearCases() {
		t.Run(testCase.name, func(t *testing.T) {
			checkBuildingsNear(t, base, token, discard, testCase)
		})
	}
	// VWorld 는 POINT(경도 위도) 순서다.
	t.Run("request_point_puts_longitude_first", func(t *testing.T) {
		checkBuildingsNearRequestPointPutsLongitudeFirst(t, base, token, discard)
	})
	// url.Error 에는 키와 좌표가 든 요청 URL 이 실린다.
	t.Run("unreachable_vworld_keeps_key_and_coordinates_out_of_logs", func(t *testing.T) {
		checkBuildingsNearUnreachableVWorldKeepsKeyAndCoordinatesOutOfLogs(t, base, token)
	})
}

type buildingsNearCase struct {
	name, vworld, want string
}

func buildBuildingsNearCases() []buildingsNearCase {
	// 가운데 점을 품은 101동(벽까지 약 26m) · 101동과 겹치고 점은 안 품은 상가(벽까지 약 9m) · 동쪽 102동 · 서쪽 이름 없는 건물
	in101 := buildingFeature("가나아파트", "101동", buildingLatitude, buildingLongitude, 0.0003)
	overlap := buildingFeature("가나상가", "", buildingLatitude, buildingLongitude+0.0002, 0.0001)
	near102 := buildingFeature("가나아파트", "102동", buildingLatitude, buildingLongitude+0.0005, 0.0001) // 벽까지 약 35m
	unnamedWest := buildingFeature("", "", buildingLatitude, buildingLongitude-0.0003, 0.0001)      // 벽까지 약 18m
	north := buildingFeature("다라빌딩", "", buildingLatitude+0.0006, buildingLongitude, 0.0001)        // 벽까지 약 55m
	point := `{"type":"Feature","geometry":{"type":"Point","coordinates":[127,37.5]},"properties":{"buld_nm":"점"}}`
	return []buildingsNearCase{
		{"containing_building_comes_before_nearer_wall", vworldOK(overlap, in101), "가나아파트 101동"},
		{"unnamed_nearest_building_keeps_its_place", vworldOK(north, near102, unnamedWest), "서울 가나구 가나로 1"},
		{"names_trimmed",
			vworldOK(buildingFeature(" 가나빌딩 ", " 1동 ", buildingLatitude, buildingLongitude, 0.0002)), "가나빌딩 1동"},
		{"non_polygon_building_skipped", vworldOK(point), "서울 가나구 가나로 1"},
		{"polygon_geometry_read", vworldOK(`{"type":"Feature","geometry":{"type":"Polygon","coordinates":` +
			`[[[126.9997,37.4997],[127.0003,37.4997],[127.0003,37.5003],[126.9997,37.5003],[126.9997,37.4997]]]},` +
			`"properties":{"buld_nm":"가나아파트","buld_nm_dc":"101동"}}`), "가나아파트 101동"},
	}
}

func checkBuildingsNear(t *testing.T, base *Server, token string, discard *slog.Logger, testCase buildingsNearCase) {
	handler := reverseRouter(base, fixedServer(t, kakaoNoName, nil), fixedServer(t, testCase.vworld, nil), discard)
	path := fmt.Sprintf("/places/reverse?latitude=%f&longitude=%f", buildingLatitude, buildingLongitude)
	recorder, out := do(t, handler, http.MethodGet, path, "", token)
	if recorder.Code != http.StatusOK || out["name"] != testCase.want {
		t.Fatalf("code=%d body=%v, want name %q", recorder.Code, out, testCase.want)
	}
}

func checkBuildingsNearRequestPointPutsLongitudeFirst(t *testing.T, base *Server, token string, discard *slog.Logger) {
	var query url.Values
	handler := reverseRouter(base, fixedServer(t, kakaoNoName, nil), fixedServer(t, vworldOK(), &query), discard)
	do(t, handler, http.MethodGet, "/places/reverse?latitude=37.5012345&longitude=127.0012345", "", token)
	if got := query.Get("geomFilter"); got != "POINT(127.0012345 37.5012345)" {
		t.Fatalf("geomFilter=%q, want POINT(127.0012345 37.5012345)", got)
	}
}

func checkBuildingsNearUnreachableVWorldKeepsKeyAndCoordinatesOutOfLogs(t *testing.T, base *Server, token string) {
	var logs bytes.Buffer
	handler := reverseRouter(base, fixedServer(t, kakaoNoName, nil), "http://127.0.0.1:9",
		slog.New(slog.NewTextHandler(&logs, nil)))
	do(t, handler, http.MethodGet, "/places/reverse?latitude=37.5662952&longitude=126.9779692", "", token)
	got := logs.String()
	if !strings.Contains(got, "vworld building") {
		t.Fatalf("VWorld 실패가 로그에 없다(실패 경로를 타지 않았다): %s", got)
	}
	if strings.Contains(got, "secretkey") || strings.Contains(got, "37.566") || strings.Contains(got, "126.977") {
		t.Fatalf("로그에 키나 좌표가 남았다: %s", got)
	}
}
