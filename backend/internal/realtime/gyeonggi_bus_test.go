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

func TestGyeonggiBusClientFetchArrival(t *testing.T) {
	const okHeader = `{"response":{"msgHeader":{"resultCode":0,"resultMessage":"정상"},"msgBody":{"busArrivalList":`
	for _, testCase := range []struct {
		name      string
		body      string
		want      BusArrival
		wantFound bool
		wantError bool
	}{
		{"two_predictions", okHeader + `[{"routeId":200000085,"flag":"PASS","predictTimeSec1":211,"predictTimeSec2":902},
			{"routeId":200000010,"flag":"PASS","predictTimeSec1":30,"predictTimeSec2":""}]}}}`,
			BusArrival{ExpectedSeconds: []int{211, 902}}, true, false},
		{"missing_prediction_is_empty_string", okHeader +
			`[{"routeId":200000085,"flag":"PASS","predictTimeSec1":"","predictTimeSec2":""}]}}}`,
			BusArrival{ExpectedSeconds: []int{}}, true, false},
		{"single_route_arrives_as_object", okHeader +
			`{"routeId":200000085,"flag":"PASS","predictTimeSec1":60,"predictTimeSec2":""}}}}`,
			BusArrival{ExpectedSeconds: []int{60}}, true, false},
		{"route_passing_stop_twice_has_no_prediction", okHeader +
			`[{"routeId":200000085,"predictTimeSec1":60,"predictTimeSec2":""},
			{"routeId":200000085,"predictTimeSec1":1500,"predictTimeSec2":""}]}}}`,
			BusArrival{ExpectedSeconds: []int{}}, true, false},
		{"no_result_is_not_an_error",
			`{"response":{"msgHeader":{"resultCode":4,"resultMessage":"결과가 존재하지 않습니다."}}}`,
			BusArrival{}, false, false},
		{"error_code_returns_error", `{"response":{"msgHeader":{"resultCode":22,"resultMessage":"한도 초과"}}}`,
			BusArrival{}, false, true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			upstream := fixedResponse(t, testCase.body)
			client := &GyeonggiBusClient{Key: "k", HTTP: upstream.Client(), Base: upstream.URL}
			got, found, err := client.FetchArrival(context.Background(), "200000085", "202000005")
			if !reflect.DeepEqual(got, testCase.want) || found != testCase.wantFound || (err != nil) != testCase.wantError {
				t.Fatalf("FetchArrival = %+v, %v, %v; want %+v, %v, error %v", got, found, err, testCase.want,
					testCase.wantFound, testCase.wantError)
			}
		})
	}
}

// unknownRouteUpstream 은 서울 API 는 모르는 노선이라 답하고 경기 API 는 90초 뒤 도착을 주는 가짜 상류다.
type unknownRouteUpstream struct {
	client     *BusClient
	seoulCalls int32
	now        time.Time // client 의 시각
}

func newUnknownRouteUpstream(t *testing.T) *unknownRouteUpstream {
	upstream := &unknownRouteUpstream{now: now}
	seoul := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&upstream.seoulCalls, 1)
		w.Write([]byte(`{"msgHeader":{"headerCd":"4","headerMsg":"결과가 없습니다."},"msgBody":{"itemList":null}}`))
	}))
	t.Cleanup(seoul.Close)
	gyeonggi := fixedResponse(t, `{"response":{"msgHeader":{"resultCode":0},"msgBody":{"busArrivalList":
		[{"routeId":200000085,"predictTimeSec1":90,"predictTimeSec2":""}]}}}`)
	upstream.client = &BusClient{Key: "k", HTTP: seoul.Client(), Base: seoul.URL,
		Gyeonggi: &GyeonggiBusClient{Key: "k", HTTP: gyeonggi.Client(), Base: gyeonggi.URL},
		Now:      func() time.Time { return upstream.now }}
	return upstream
}

// 서울 API 가 모르는 노선은 경기도 노선만 경기 API 로 묻고 한 시간 동안 서울 API 에는 다시 묻지 않는다.
func TestBusClientFetchArrivalUnknownRoute(t *testing.T) {
	ctx := context.Background()
	const incheonRouteID, incheonStationID = "165000100", "165000001"

	t.Run("gyeonggi_route_answered_by_gyeonggi_api", func(t *testing.T) {
		got, found, err := newUnknownRouteUpstream(t).client.FetchArrival(ctx, "200000085", "202000005")
		if want := (BusArrival{ExpectedSeconds: []int{90}}); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("FetchArrival = %+v, %v, %v; want %+v, true, nil", got, found, err, want)
		}
	})
	t.Run("gyeonggi_route_not_asked_again_to_seoul_api", func(t *testing.T) {
		upstream := newUnknownRouteUpstream(t)
		upstream.client.FetchArrival(ctx, "200000085", "202000005")
		upstream.now = upstream.now.Add(time.Minute)
		upstream.client.FetchArrival(ctx, "200000085", "202000005")
		if calls := atomic.LoadInt32(&upstream.seoulCalls); calls != 1 {
			t.Errorf("seoul calls = %d, want 1", calls)
		}
	})
	t.Run("other_route_not_found_without_error", func(t *testing.T) {
		got, found, err := newUnknownRouteUpstream(t).client.FetchArrival(ctx, incheonRouteID, incheonStationID)
		if found || err != nil {
			t.Errorf("FetchArrival = %+v, %v, %v; want not found, nil", got, found, err)
		}
	})
	t.Run("other_route_asked_again_after_cache_expires", func(t *testing.T) {
		upstream := newUnknownRouteUpstream(t)
		upstream.client.FetchArrival(ctx, incheonRouteID, incheonStationID)
		upstream.now = upstream.now.Add(time.Minute)
		upstream.client.FetchArrival(ctx, incheonRouteID, incheonStationID)
		if calls := atomic.LoadInt32(&upstream.seoulCalls); calls != 2 {
			t.Errorf("seoul calls = %d, want 2", calls)
		}
	})
}
