package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

// incheonIDPrefix 는 서울 버스 API 의 노선 ID 와 정류장 ID 가운데 인천 것의 앞자리다.
const incheonIDPrefix = "16"

// 서울 버스 API 는 인천 정류장과 인천 노선 경로의 좌표를 옛 측지계 값으로 준다(실측). 인천과 경기 버스 자료의 같은 정류장과
// 견준 차이의 중앙값이며, API 가 값을 바로잡으면 지운다.
const (
	incheonLatitudeShift  = 0.002785
	incheonLongitudeShift = 0.000797
)

// LoadBusRoutes 는 한 줄에 노선 하나씩 담긴 JSON 파일(otp/bus_routes.py 산출)을 읽는다.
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

// MergeBusRoutes 는 서울 버스 API 노선에 그 밖의 경기·인천 노선을 더한다. 양쪽에 있는 노선은 정류장별 첫차와 구간 속도가 있는
// 서울 버스 API 것을 쓰고, 그 인천 좌표를 바로잡는다.
func MergeBusRoutes(seoulRoutes, areaRoutes []BusRoute) []BusRoute {
	areaStops := map[string]seoulbus.Stop{}
	for _, route := range areaRoutes {
		for _, stop := range route.Stops {
			areaStops[stop.StationID] = stop
		}
	}
	merged := make([]BusRoute, 0, len(seoulRoutes)+len(areaRoutes))
	isKnown := map[string]bool{}
	for _, route := range seoulRoutes {
		merged = append(merged, fixIncheonCoordinates(route, areaStops))
		isKnown[route.Route.ID] = true
	}
	for _, route := range areaRoutes {
		if !isKnown[route.Route.ID] {
			merged = append(merged, route)
		}
	}
	return merged
}

func fixIncheonCoordinates(route BusRoute, areaStops map[string]seoulbus.Stop) BusRoute {
	stops := make([]seoulbus.Stop, len(route.Stops))
	for i, stop := range route.Stops {
		if strings.HasPrefix(stop.StationID, incheonIDPrefix) {
			if areaStop, ok := areaStops[stop.StationID]; ok {
				stop.Latitude, stop.Longitude = areaStop.Latitude, areaStop.Longitude
			} else {
				stop.Latitude, stop.Longitude = shiftIncheon(stop.Latitude, stop.Longitude)
			}
		}
		stops[i] = stop
	}
	route.Stops = stops
	if strings.HasPrefix(route.Route.ID, incheonIDPrefix) {
		path := make([]seoulbus.PathPoint, len(route.Path))
		for i, point := range route.Path {
			point.Latitude, point.Longitude = shiftIncheon(point.Latitude, point.Longitude)
			path[i] = point
		}
		route.Path = path
	}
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
