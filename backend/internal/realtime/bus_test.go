package realtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestBusClientFetchArrival(t *testing.T) {
	ctx := context.Background()
	upstream := fixedResponse(t, `{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
	 {"stId":"1","arrmsg1":"곧 도착","exps1":"0","arrmsg2":"","exps2":""},
	 {"stId":"2","arrmsg1":"운행종료","exps1":"0","arrmsg2":"운행종료","exps2":"0"}]}}`)

	t.Run("arriving_soon_with_zero_seconds_kept_as_zero", func(t *testing.T) {
		client := &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL}
		got, found, err := client.FetchArrival(ctx, "100100063", "1")
		if want := (BusArrival{ExpectedSeconds: []int{0}}); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("FetchArrival = %+v, %v, %v; want %+v, true, nil", got, found, err, want)
		}
	})
	t.Run("ended_service_has_no_eta_and_marks_ended", func(t *testing.T) {
		client := &BusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL}
		got, found, err := client.FetchArrival(ctx, "100100063", "2")
		want := BusArrival{ExpectedSeconds: []int{}, Ended: true}
		if err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("FetchArrival = %+v, %v, %v; want %+v, true, nil", got, found, err, want)
		}
	})

	// 캐시된 상대 ETA 는 조회 시각 기준이다. 30초 안에 다시 쓰면 경과시간을 빼야 같은 차를 같은 절대 시각으로 본다.
	t.Run("cached_eta_subtracts_elapsed_seconds", func(t *testing.T) {
		var calls int32
		cached := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&calls, 1)
			w.Write([]byte(`{"msgHeader":{"headerCd":"0","headerMsg":"ok"},"msgBody":{"itemList":[
			 {"stId":"1","arrmsg1":"10분후[6번째 전]","exps1":"600","arrmsg2":"출발대기","exps2":"0"}]}}`))
		}))
		defer cached.Close()
		clock := now
		client := &BusClient{Key: "k", HTTP: cached.Client(), Base: cached.URL, Now: func() time.Time { return clock }}
		client.FetchArrival(ctx, "1", "1")
		clock = clock.Add(20 * time.Second)
		got, _, err := client.FetchArrival(ctx, "1", "1")
		if err != nil || !reflect.DeepEqual(got.ExpectedSeconds, []int{580}) || atomic.LoadInt32(&calls) != 1 {
			t.Fatalf("ExpectedSeconds=%v err=%v calls=%d, want [580], nil, 1", got.ExpectedSeconds, err, calls)
		}
	})
}
