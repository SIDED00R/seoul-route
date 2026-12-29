// Package groundpressure 는 지하철역 근처 지상의 지금 기압을 계산한다. 폰이 밖에서 기압을 잰 적이 없을 때(지하에서 안내를
// 처음 켰을 때) 앱이 지상 기준으로 쓴다.
package groundpressure

import (
	"context"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// stationsCSV 는 역 이름, 역 노드 좌표(OSM), 지상 높이(해발 m, 서울교통공사 역사 심도 정보의 지반고 − 100)다.
//
//go:embed stations.csv
var stationsCSV string

var stations = mustParseStations(stationsCSV)

const (
	defaultBaseURL = "https://api.open-meteo.com"
	// 해면기압은 서울 안에서 거의 같아 한 지점(시청)만 묻는다. 사용자 위치를 외부로 보내지 않는 이유이기도 하다.
	weatherQuery = "/v1/forecast?latitude=37.5665&longitude=126.9780&current=pressure_msl,temperature_2m"
	// weatherTTL: Open-Meteo 의 current 는 15분 간격 값이다.
	weatherTTL = 15 * time.Minute
	// nearStationMeters: 이보다 먼 역의 지상 높이는 쓰지 않는다. 지하 승강장에서 받은 위치가 역 노드에서 벗어나는 만큼이고,
	// 더 멀면 언덕 때문에 지상 높이가 달라진다.
	nearStationMeters = 250
	// hypsometricMetersPerKelvin 은 건조공기 기체상수 ÷ 중력가속도(m/K)다. 여기에 절대온도를 곱하면 기압이 1/e 로 주는 높이다.
	hypsometricMetersPerKelvin = 29.27
)

type station struct {
	latitude, longitude, elevationMeters float64
}

type weather struct {
	seaLevelHpa, temperatureCelsius float64
}

// Estimator 는 역 지상의 기압을 낸다. 날씨는 weatherTTL 동안 다시 묻지 않는다.
type Estimator struct {
	HTTP *http.Client
	Base string // 비면 defaultBaseURL

	mutex   sync.Mutex
	weather weather
	expires time.Time
}

func mustParseStations(data string) []station {
	rows, err := csv.NewReader(strings.NewReader(data)).ReadAll()
	if err != nil {
		panic("stations.csv: " + err.Error())
	}
	parsed := make([]station, 0, len(rows))
	for _, row := range rows[1:] {
		var values [3]float64
		for i := range values {
			if values[i], err = strconv.ParseFloat(row[i+1], 64); err != nil {
				panic("stations.csv " + row[0] + ": " + err.Error())
			}
		}
		parsed = append(parsed, station{values[0], values[1], values[2]})
	}
	return parsed
}

// EstimateAt 은 좌표에서 가장 가까운 역의 지상 기압(hPa)이다. 가까운 역이 없으면 ok 가 false 다.
func (e *Estimator) EstimateAt(ctx context.Context, latitude, longitude float64) (hpa float64, ok bool, err error) {
	elevationMeters, ok := nearestElevation(latitude, longitude)
	if !ok {
		return 0, false, nil
	}
	now, err := e.loadWeather(ctx)
	if err != nil {
		return 0, false, err
	}
	scaleHeightMeters := hypsometricMetersPerKelvin * (now.temperatureCelsius + 273.15)
	return now.seaLevelHpa * math.Exp(-elevationMeters/scaleHeightMeters), true, nil
}

func nearestElevation(latitude, longitude float64) (meters float64, ok bool) {
	nearestMeters := float64(nearStationMeters)
	for _, candidate := range stations {
		distanceMeters := geo.DistanceMeters(latitude, longitude, candidate.latitude, candidate.longitude)
		if distanceMeters <= nearestMeters {
			nearestMeters, meters, ok = distanceMeters, candidate.elevationMeters, true
		}
	}
	return meters, ok
}

func (e *Estimator) loadWeather(ctx context.Context) (weather, error) {
	e.mutex.Lock()
	defer e.mutex.Unlock()
	if time.Now().Before(e.expires) {
		return e.weather, nil
	}
	fetched, err := e.fetchWeather(ctx)
	if err != nil {
		return weather{}, err
	}
	e.weather, e.expires = fetched, time.Now().Add(weatherTTL)
	return fetched, nil
}

func (e *Estimator) fetchWeather(ctx context.Context) (weather, error) {
	base := e.Base
	if base == "" {
		base = defaultBaseURL
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+weatherQuery, nil)
	if err != nil {
		return weather{}, err
	}
	response, err := e.HTTP.Do(request)
	if err != nil {
		return weather{}, fmt.Errorf("open-meteo: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return weather{}, fmt.Errorf("open-meteo: HTTP %d", response.StatusCode)
	}
	var out struct {
		Current struct {
			SeaLevelHpa        *float64 `json:"pressure_msl"`
			TemperatureCelsius *float64 `json:"temperature_2m"`
		} `json:"current"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&out); err != nil {
		return weather{}, fmt.Errorf("open-meteo: 응답 파싱 실패: %w", err)
	}
	if out.Current.SeaLevelHpa == nil || out.Current.TemperatureCelsius == nil {
		return weather{}, fmt.Errorf("open-meteo: 응답에 기압이나 기온이 없음")
	}
	return weather{*out.Current.SeaLevelHpa, *out.Current.TemperatureCelsius}, nil
}
