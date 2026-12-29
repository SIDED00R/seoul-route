package realtime

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
)

// 신길에 용산까지만 가는 열차, 대방과 남영을 지나치는 급행, 완행이 차례로 온다. API 는 급행의 방면도 완행의 다음 역으로 준다.
const boardableTrains = `{"realtimeArrivalList":[
 {"subwayId":"1001","trainLineNm":"용산행 - 대방방면","barvlDt":"120","arvlCd":"99","bstatnNm":"용산","btrainSttus":"일반"},
 {"subwayId":"1001","trainLineNm":"서울행 - 대방방면 (급행)","barvlDt":"300","arvlCd":"99","bstatnNm":"서울","btrainSttus":"급행"},
 {"subwayId":"1001","trainLineNm":"서울행 - 대방방면","barvlDt":"480","arvlCd":"99","bstatnNm":"서울","btrainSttus":"일반"}]}`

func TestCorrectorAdjustChoosesBoardableTrain(t *testing.T) {
	for _, test := range []struct {
		name, trip, next, to string
		want                 []int
	}{
		{"train_terminating_before_destination_skipped", "seoul:모름", "대방(1호선)", "서울(1호선)", []int{300, 480}},
		{"express_passing_destination_skipped", "seoul:모름", "대방(1호선)", "남영(1호선)", []int{480}},
		{"local_leg_skips_express", "seoul:완행", "대방(1호선)", "서울(1호선)", []int{480}},
		{"express_leg_matches_local_direction_name", "seoul:급행", "노량진(1호선)", "서울(1호선)", []int{300}},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := fixedResponse(t, boardableTrains)
			corrector := &Corrector{Subway: &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
				Patterns: loadBoardPatterns(t), Now: func() time.Time { return now }}
			leg := otp.Leg{Mode: "SUBWAY", Route: "1호선", TripID: test.trip, FromName: "신길(1호선)",
				NextStop: test.next, ToName: test.to}
			got := corrector.Adjust(context.Background(), []otp.Itinerary{itinerary(60, leg)})[0].Legs[1]
			if !reflect.DeepEqual(got.RealtimeArrivalsSeconds, test.want) || got.Start != at(test.want[0]) {
				t.Errorf("arrivals = %v, start = %s; want %v, %s",
					got.RealtimeArrivalsSeconds, got.Start, test.want, at(test.want[0]))
			}
		})
	}
}
