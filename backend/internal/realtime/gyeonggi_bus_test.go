package realtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestGyeonggiBusClientArrival(t *testing.T) {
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
			got, found, err := client.Arrival(context.Background(), "200000085", "202000005")
			if !reflect.DeepEqual(got, testCase.want) || found != testCase.wantFound || (err != nil) != testCase.wantError {
				t.Fatalf("Arrival = %+v, %v, %v; want %+v, %v, error %v", got, found, err, testCase.want, testCase.wantFound,
					testCase.wantError)
			}
		})
	}
}

// 서울 API 가 모르는 노선은 경기도 노선만 경기 API 로 묻고 서울 API 에는 다시 묻지 않는다. 그 밖의 노선은 cacheTTL 뒤에 다시
// 묻는다.
func TestBusClientArrivalUnknownRoute(t *testing.T) {
	var seoulCalls int32
	seoul := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&seoulCalls, 1)
		w.Write([]byte(`{"msgHeader":{"headerCd":"4","headerMsg":"결과가 없습니다."},"msgBody":{"itemList":null}}`))
	}))
	defer seoul.Close()
	gyeonggi := fixedResponse(t, `{"response":{"msgHeader":{"resultCode":0},"msgBody":{"busArrivalList":
		[{"routeId":200000085,"predictTimeSec1":90,"predictTimeSec2":""}]}}}`)
	client := &BusClient{Key: "k", HTTP: seoul.Client(), Base: seoul.URL,
		Gyeonggi: &GyeonggiBusClient{Key: "k", HTTP: gyeonggi.Client(), Base: gyeonggi.URL}}
	ctx := context.Background()
	for range 2 {
		got, found, err := client.Arrival(ctx, "200000085", "202000005")
		if want := (BusArrival{ExpectedSeconds: []int{90}}); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("Arrival(gyeonggi) = %+v, %v, %v; want %+v, true, nil", got, found, err, want)
		}
	}
	if calls := atomic.LoadInt32(&seoulCalls); calls != 1 {
		t.Errorf("seoul calls = %d, want 1", calls)
	}
	const incheonRouteID = "165000100"
	if got, found, err := client.Arrival(ctx, incheonRouteID, "165000001"); found || err != nil {
		t.Errorf("Arrival(incheon) = %+v, %v, %v; want not found, nil", got, found, err)
	}
	entry := client.cache[incheonRouteID]
	entry.at = entry.at.Add(-2 * cacheTTL)
	client.cache[incheonRouteID] = entry
	if _, _, err := client.Arrival(ctx, incheonRouteID, "165000001"); err != nil {
		t.Errorf("Arrival(incheon) again = %v, want nil", err)
	}
	if calls := atomic.LoadInt32(&seoulCalls); calls != 3 {
		t.Errorf("seoul calls after cacheTTL = %d, want 3", calls)
	}
}
