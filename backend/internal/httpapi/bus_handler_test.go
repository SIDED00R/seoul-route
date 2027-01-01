package httpapi

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
)

// 정류장 1은 첫차 전의 심야버스, 정류장 2는 10초 뒤와 10분 뒤에 버스가 온다.
const busArrivalsBody = `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
	{"stId":"1","arrmsg1":"운행종료","exps1":"0","arrmsg2":"운행종료","exps2":"0"},
	{"stId":"2","arrmsg1":"10초후[0번째 전]","exps1":"10","arrmsg2":"10분후[5번째 전]","exps2":"600"}]}}`

func TestHandleBusArrivals(t *testing.T) {
	base, pool := testServer(t)
	token, _ := login(t, base.Router(), pool, "")
	now := time.Now()
	server := freshServer(base)
	server.Bus = &realtime.BusClient{
		Key: "KEY", HTTP: http.DefaultClient, Base: fixedServer(t, busArrivalsBody, nil),
		Now: func() time.Time { return now },
	}
	handler := server.Router()

	t.Run("night_bus_before_first_run_is_not_ended", func(t *testing.T) {
		_, out := do(t, handler, http.MethodGet, "/bus/arrivals?route_id=seoul:B_1&stop_id=seoul:BS_1&route=N26", "", token)
		if out["ended"] != false {
			t.Errorf("ended=%v, want false", out["ended"])
		}
	})
	// 앱은 방금 온 차를 잠시 더 보여 준다. 여기서 빼면 기다리던 차가 들어오는 동안 다음 차만 보인다.
	t.Run("bus_due_while_cached_keeps_negative_seconds", func(t *testing.T) {
		const path = "/bus/arrivals?route_id=seoul:B_1&stop_id=seoul:BS_2&route=402"
		do(t, handler, http.MethodGet, path, "", token)
		now = now.Add(20 * time.Second)
		_, out := do(t, handler, http.MethodGet, path, "", token)
		want := []any{map[string]any{"seconds": -10.0}, map[string]any{"seconds": 580.0}}
		if !reflect.DeepEqual(out["arrivals"], want) {
			t.Errorf("arrivals=%v, want %v", out["arrivals"], want)
		}
	})
}
