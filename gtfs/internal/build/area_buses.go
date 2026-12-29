package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// incheonIDPrefix 는 서울 버스 API 의 노선 ID 와 정류장 ID 가운데 인천 것의 앞자리다.
const incheonIDPrefix = "16"

// 서울 버스 API 는 인천 정류장의 좌표를 옛 측지계 값으로 준다(실측). 서울과 경기 노선이 서지 않고 지나는 인천 지점은 맞는
// 값이다(실측). 인천과 경기 버스 자료의 같은 정류장과 견준 차이의 중앙값이며, API 가 값을 바로잡으면 지운다.
const (
	incheonLatitudeShift  = 0.002785
	incheonLongitudeShift = 0.000797
)

// unboardableRouteName 은 정류장에서 바로 탈 수 없는 노선의 이름이다: 예약 버스, 경기 프리미엄버스(P 와 숫자로 시작, 전 좌석
// 예약제), 호출 버스, 학생 통학 버스.
var unboardableRouteName = regexp.MustCompile(`예약|^P\d|콜버스|DRT|학생|통학|학통`)

// intercityRouteIDs 는 서울 버스 API 에 시내버스처럼 들어 있는 동서울터미널 출발 시외버스다. API 에 시외버스 구분이 없어 ID 로
// 적는다.
var intercityRouteIDs = map[string]bool{
	"241000820": true, "241000830": true, "241003280": true, "241006190": true, "241006200": true,
}

// LoadBusRoutes 는 한 줄에 노선 하나씩 담긴 JSON 파일(otp/bus/bus_routes.py 산출)을 읽는다.
func LoadBusRoutes(path string) ([]BusRoute, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var routes []BusRoute
	decoder := json.NewDecoder(file)
	for {
		var route BusRoute
		if err := decoder.Decode(&route); errors.Is(err, io.EOF) {
			return routes, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		routes = append(routes, route)
	}
}

// MergeBusRoutes 는 서울 버스 API 노선에 그 밖의 경기·인천 노선을 더하고 정류장에서 바로 탈 수 없는 노선을 뺀다. 양쪽에 있는
// 노선은 정류장별 첫차와 구간 속도가 있는 서울 버스 API 것을 쓰고, 그 인천 정류장 좌표를 바로잡는다. 그쪽에 배차나 첫차·막차가
// 없으면 경기·인천 자료를 쓴다.
func MergeBusRoutes(seoulRoutes, areaRoutes []BusRoute) []BusRoute {
	areaStops := map[string]seoulbus.Stop{}
	areaPaths := map[string][]seoulbus.PathPoint{}
	for _, route := range areaRoutes {
		areaPaths[route.Route.ID] = route.Path
		for _, stop := range route.Stops {
			areaStops[stop.StationID] = stop
		}
	}
	merged := make([]BusRoute, 0, len(seoulRoutes)+len(areaRoutes))
	isKnown := map[string]bool{}
	for _, route := range seoulRoutes {
		areaPath, isInArea := areaPaths[route.Route.ID]
		if isInArea && (&busLine{bus: route}).readService() != "" {
			continue
		}
		route = fixIncheonStops(route, areaStops)
		route.AreaPath = areaPath
		merged = append(merged, route)
		isKnown[route.Route.ID] = true
	}
	for _, route := range areaRoutes {
		if !isKnown[route.Route.ID] {
			merged = append(merged, route)
		}
	}
	return slices.DeleteFunc(merged, func(route BusRoute) bool {
		return intercityRouteIDs[route.Route.ID] || unboardableRouteName.MatchString(route.Route.Name)
	})
}

// fixIncheonStops 는 인천 정류장의 좌표를 경기·인천 자료의 값으로 바꾼다. 그 자료는 서지 않는 곳을 이름에 적으므로
// (busNoBoarding) 번호 자리의 미정차 표시는 지운다. 그 자료에 없으면 인천 노선의 정류장만 옮긴다.
func fixIncheonStops(route BusRoute, areaStops map[string]seoulbus.Stop) BusRoute {
	stops := make([]seoulbus.Stop, len(route.Stops))
	for i, stop := range route.Stops {
		if strings.HasPrefix(stop.StationID, incheonIDPrefix) {
			if areaStop, ok := areaStops[stop.StationID]; ok {
				stop.Latitude, stop.Longitude = areaStop.Latitude, areaStop.Longitude
				stop.Number = ""
			} else if strings.HasPrefix(route.Route.ID, incheonIDPrefix) {
				stop.Latitude, stop.Longitude = shiftIncheon(stop.Latitude, stop.Longitude)
			}
		}
		stops[i] = stop
	}
	route.Stops = stops
	return route
}

// shiftIncheon 은 옛 측지계 좌표를 옮긴다. 숫자가 아니면 그대로 돌려준다.
func shiftIncheon(latitude, longitude string) (shiftedLatitude, shiftedLongitude string) {
	y, err1 := strconv.ParseFloat(strings.TrimSpace(latitude), 64)
	x, err2 := strconv.ParseFloat(strings.TrimSpace(longitude), 64)
	if err1 != nil || err2 != nil {
		return latitude, longitude
	}
	return strconv.FormatFloat(y+incheonLatitudeShift, 'f', 6, 64),
		strconv.FormatFloat(x+incheonLongitudeShift, 'f', 6, 64)
}
