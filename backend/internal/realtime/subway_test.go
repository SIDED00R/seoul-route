package realtime

import (
	"context"
	"reflect"
	"testing"
)

func TestSubwayClientTrains(t *testing.T) {
	t.Run("train_line_names_parsed_to_next_stop", func(t *testing.T) {
		upstream := fixedResponse(t, `{"errorMessage":{"status":200,"code":"INFO-000","message":"ok"},"realtimeArrivalList":[
		 {"subwayId":"1065","trainLineNm":"인천공항2터미널행 - 공덕방면 (급행) (막차)","barvlDt":"120","arvlCd":"99"},
		 {"subwayId":"1065","trainLineNm":"서울","barvlDt":"0","arvlCd":"99"}]}`)
		client := &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL}
		got, err := client.Trains(context.Background(), "서울")
		want := []SubwayTrain{{SubwayID: "1065", NextStop: "공덕", ETASeconds: 120, Known: true},
			{SubwayID: "1065", NextStop: "", ETASeconds: 0, Known: false}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Trains = %+v, %v; want %+v, nil", got, err, want)
		}
	})
}
