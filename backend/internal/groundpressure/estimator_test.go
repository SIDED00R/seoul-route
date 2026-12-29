package groundpressure

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestEstimator(t *testing.T, body string) (estimator *Estimator, calls *int) {
	t.Helper()
	calls = new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*calls++
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return &Estimator{HTTP: server.Client(), Base: server.URL}, calls
}

func TestEstimatorEstimateAt(t *testing.T) {
	// 사당역 지상은 해발 17.8m 다. 0°C 에서 17.8m 는 약 2.25hPa 라 해면기압 1013.25 가 1011.0 이 된다.
	t.Run("near_station_lowers_sea_level_pressure_by_ground_elevation", func(t *testing.T) {
		estimator, _ := newTestEstimator(t, `{"current":{"pressure_msl":1013.25,"temperature_2m":0}}`)
		hpa, ok, err := estimator.EstimateAt(context.Background(), 37.4766, 126.9816)
		if err != nil || !ok || math.Abs(hpa-1011.0) > 0.05 {
			t.Fatalf("hpa=%v ok=%v err=%v, want about 1011.0", hpa, ok, err)
		}
	})
	t.Run("second_call_within_ttl_reuses_weather", func(t *testing.T) {
		estimator, calls := newTestEstimator(t, `{"current":{"pressure_msl":1013.25,"temperature_2m":0}}`)
		first, _, firstErr := estimator.EstimateAt(context.Background(), 37.4766, 126.9816)
		second, _, secondErr := estimator.EstimateAt(context.Background(), 37.4766, 126.9816)
		if firstErr != nil || secondErr != nil || first != second || *calls != 1 {
			t.Fatalf("hpa=%v,%v err=%v,%v calls=%d, want same hpa, nil, 1", first, second, firstErr, secondErr, *calls)
		}
	})
	t.Run("away_from_stations_returns_not_ok_without_weather_call", func(t *testing.T) {
		estimator, calls := newTestEstimator(t, `{}`)
		if _, ok, err := estimator.EstimateAt(context.Background(), 37.6584, 126.9780); ok || err != nil || *calls != 0 {
			t.Fatalf("ok=%v err=%v calls=%d, want false nil 0", ok, err, *calls)
		}
	})
	t.Run("weather_without_pressure_returns_error", func(t *testing.T) {
		estimator, _ := newTestEstimator(t, `{"current":{"temperature_2m":0}}`)
		if _, _, err := estimator.EstimateAt(context.Background(), 37.4766, 126.9816); err == nil {
			t.Fatal("err=nil, want error")
		}
	})
}
