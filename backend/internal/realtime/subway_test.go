package realtime

import (
	"context"
	"reflect"
	"testing"
)

func TestSubwayClientFetchTrains(t *testing.T) {
	t.Run("train_line_names_parsed_to_next_stop", func(t *testing.T) {
		upstream := fixedResponse(t, `{"errorMessage":{"status":200,"code":"INFO-000","message":"ok"},"realtimeArrivalList":[
		 {"subwayId":"1065","trainLineNm":"인천공항2터미널행 - 공덕방면 (급행) (막차)","barvlDt":"120","arvlCd":"99"},
		 {"subwayId":"1065","trainLineNm":"서울","barvlDt":"0","arvlCd":"99"}]}`)
		client := &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL}
		got, err := client.FetchTrains(context.Background(), "서울")
		want := []SubwayTrain{{SubwayID: "1065", NextStop: "공덕", ETASeconds: 120, Known: true},
			{SubwayID: "1065", NextStop: "", ETASeconds: 0, Known: false}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("FetchTrains = %+v, %v; want %+v, nil", got, err, want)
		}
	})
	t.Run("station_without_trains_returns_empty_list", func(t *testing.T) {
		upstream := fixedResponse(t, `{"status":500,"code":"INFO-200","message":"해당하는 데이터가 없습니다.","total":0}`)
		client := &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL}
		if got, err := client.FetchTrains(context.Background(), "서울"); err != nil || len(got) != 0 {
			t.Fatalf("FetchTrains = %+v, %v; want empty, nil", got, err)
		}
	})
	t.Run("rejected_key_returns_error", func(t *testing.T) {
		upstream := fixedResponse(t, `{"status":500,"code":"INFO-100","message":"인증키가 유효하지 않습니다.","total":0}`)
		client := &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL}
		if got, err := client.FetchTrains(context.Background(), "서울"); err == nil {
			t.Fatalf("FetchTrains = %+v, nil; want error", got)
		}
	})
	t.Run("arrival_code_ignored_for_train_still_at_another_station", func(t *testing.T) {
		upstream := fixedResponse(t, `{"realtimeArrivalList":[
		 {"subwayId":"1008","trainLineNm":"별내행 - 잠실방면","barvlDt":"0","arvlCd":"1","arvlMsg2":"[5]번째 전역 (복정)"},
		 {"subwayId":"1008","trainLineNm":"별내행 - 잠실방면","barvlDt":"0","arvlCd":"1","arvlMsg2":"전역 진입"},
		 {"subwayId":"1008","trainLineNm":"모란행 - 송파방면","barvlDt":"0","arvlCd":"0","arvlMsg2":"석촌 진입"}]}`)
		client := &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL}
		got, err := client.FetchTrains(context.Background(), "석촌")
		want := []SubwayTrain{{SubwayID: "1008", NextStop: "잠실"}, {SubwayID: "1008", NextStop: "잠실"},
			{SubwayID: "1008", NextStop: "송파", Known: true}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("FetchTrains = %+v, %v; want %+v, nil", got, err, want)
		}
	})
}
