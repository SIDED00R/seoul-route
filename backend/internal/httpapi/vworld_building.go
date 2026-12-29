package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// buildingRadiusMeters: 이름 후보로 받을 건물까지의 상한(m, VWorld buffer). 아파트 단지 안 실내 GPS 정지 표본과 현재
// 위치 버튼 좌표가 가장 가까운 건물 벽에서 떨어진 거리를 덮는 값이다(실측).
// 건물 사이 좌표에서 이름이 주소로 떨어지면 늘리고, 옆 건물 이름이 나오면 줄인다.
const buildingRadiusMeters = 30

// buildingTimeout: VWorld 건물 조회 한 번의 상한. 넘기면 fetchBuildingsNear 는 nil 이고 핸들러는 카카오 이름으로 답한다
// (앱은 /places/reverse 를 10초에 끊는다).
const buildingTimeout = 3 * time.Second

// vworldBuildings 는 VWorld 2D 데이터 API 도로명주소건물(LT_C_SPBD) 응답 중 쓰는 필드다.
type vworldBuildings struct {
	Response struct {
		Status string `json:"status"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
		Result struct {
			FeatureCollection struct {
				Features []struct {
					Geometry struct {
						Type        string          `json:"type"`
						Coordinates json.RawMessage `json:"coordinates"`
					} `json:"geometry"`
					Properties struct {
						Name   string `json:"buld_nm"`    // 건물명(예: "가나아파트")
						Detail string `json:"buld_nm_dc"` // 상세 건물명(예: "101동")
					} `json:"properties"`
				} `json:"features"`
			} `json:"featureCollection"`
		} `json:"result"`
	} `json:"response"`
}

// nearBuilding 은 VWorld 건물 하나와 좌표까지 거리(m, 좌표를 품으면 0)다. 이름은 앞뒤 공백을 뗀 값이다.
type nearBuilding struct {
	name           string // 건물명(예: "가나아파트"), 없을 수 있다
	detail         string // 상세 건물명(예: "101동"), 없을 수 있다
	distanceMeters float64
}

// fetchBuildingsNear 는 buildingRadiusMeters 안 VWorld 도로명주소건물을 가까운 순으로 돌려준다.
// 건물이 없거나, 키가 없거나, 호출이 실패하면 nil.
func (s *Server) fetchBuildingsNear(ctx context.Context, latitude, longitude float64) []nearBuilding {
	if s.VWorldKey == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, buildingTimeout)
	defer cancel()
	request, err := s.buildingRequest(ctx, latitude, longitude)
	if err != nil {
		return nil // 주소가 고정이라 나지 않는다. 오류 원문에는 키와 좌표가 든 URL 이 실려 남기지 않는다
	}
	response, err := s.HTTP.Do(request)
	if err != nil {
		// url.Error 에는 키와 좌표가 든 요청 URL 이 실린다.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		s.Log.Warn("vworld building", "err", err)
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		s.Log.Warn("vworld building", "status", response.StatusCode)
		return nil
	}
	var out vworldBuildings
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&out); err != nil {
		s.Log.Warn("vworld building", "err", "응답 파싱 실패")
		return nil
	}
	// 반경 안에 건물이 없으면 OK 에 빈 목록 또는 NOT_FOUND 다.
	switch out.Response.Status {
	case "OK":
	case "NOT_FOUND":
		return nil
	default:
		s.Log.Warn("vworld building", "status", out.Response.Status, "code", out.Response.Error.Code)
		return nil
	}
	return rankBuildings(out, latitude, longitude)
}

func (s *Server) buildingRequest(ctx context.Context, latitude, longitude float64) (*http.Request, error) {
	parameters := url.Values{
		"service": {"data"}, "request": {"GetFeature"}, "data": {"LT_C_SPBD"}, "key": {s.VWorldKey},
		"format": {"json"}, "crs": {"EPSG:4326"}, "geometry": {"true"}, "size": {"30"},
		"geomFilter": {
			"POINT(" + strconv.FormatFloat(longitude, 'f', 7, 64) + " " + strconv.FormatFloat(latitude, 'f', 7, 64) + ")",
		},
		"buffer": {strconv.Itoa(buildingRadiusMeters)},
	}
	return http.NewRequestWithContext(ctx, http.MethodGet, s.vworldBase()+"/req/data?"+parameters.Encode(), nil)
}

// rankBuildings 는 응답의 건물을 좌표에서 가까운 순으로 돌려준다. 좌표를 읽지 못한 건물은 뺀다.
func rankBuildings(out vworldBuildings, latitude, longitude float64) []nearBuilding {
	var near []nearBuilding
	for _, feature := range out.Response.Result.FeatureCollection.Features {
		meters := math.Inf(1)
		for _, rings := range polygons(feature.Geometry.Type, feature.Geometry.Coordinates) {
			meters = math.Min(meters, geo.DistanceToPolygonMeters(latitude, longitude, rings))
		}
		if math.IsInf(meters, 1) { // 좌표를 읽지 못한 건물
			continue
		}
		near = append(near,
			nearBuilding{strings.TrimSpace(feature.Properties.Name), strings.TrimSpace(feature.Properties.Detail), meters})
	}
	sort.SliceStable(near, func(i, j int) bool { return near[i].distanceMeters < near[j].distanceMeters })
	return near
}

// polygons 는 GeoJSON Polygon·MultiPolygon 좌표를 다각형 목록으로 읽는다. 다른 형식이나 깨진 좌표면 nil.
func polygons(geometryType string, raw json.RawMessage) [][][][2]float64 {
	switch geometryType {
	case "Polygon":
		var polygon [][][2]float64
		if json.Unmarshal(raw, &polygon) == nil {
			return [][][][2]float64{polygon}
		}
	case "MultiPolygon":
		var multiPolygon [][][][2]float64
		if json.Unmarshal(raw, &multiPolygon) == nil {
			return multiPolygon
		}
	}
	return nil
}
