package realtime

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
)

// 노량진에서 용산 방면 열차는 완행이 대방·노량진·용산·남영에 서고, 급행은 남영을 지나친다. 청량리행은 급행뿐이다. 노량진에서
// 출발하는 완행은 승강장 번호를 모른다.
const boardPatterns = `{"patterns":[
 {"line":"1호선","stations":["신길","대방","노량진","용산","남영","서울"],"seconds":[0,120,240,400,520,640],
  "platforms":["1","1","1","1","1",""]},
 {"line":"1호선","express":true,"stations":["신길","노량진","용산","서울"],"seconds":[0,200,350,560],
  "platforms":["3","3","3",""]},
 {"line":"1호선","express":true,"stations":["신길","노량진","용산","청량리"],"seconds":[0,200,350,900]},
 {"line":"1호선","stations":["노량진","용산","남영","서울"],"seconds":[0,160,280,400]},
 {"line":"1호선","stations":["서울","남영","용산","노량진","대방","신길"],"seconds":[0,120,240,400,520,640]},
 {"line":"1호선","stations":["신길","대방","노량진","용산"],"seconds":[0,120,240,400]}],
 "trips":{"완행":0,"급행":1}}`

func loadBoardPatterns(t *testing.T) *railpattern.Index {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rail-patterns.json")
	if err := os.WriteFile(path, []byte(boardPatterns), 0o644); err != nil {
		t.Fatal(err)
	}
	patterns, err := railpattern.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return patterns
}

func TestArrivalBoardFindNext(t *testing.T) {
	// 신길에 있던 급행, 대방에 있던 완행(1분 전 위치), 반대 방면, 이미 떠난 열차, 일반으로 표시된 급행.
	upstream := fixedResponse(t, `{"realtimeArrivalList":[
	 {"subwayId":"1001","trainLineNm":"서울행 - 용산방면 (급행)","barvlDt":"0","arvlCd":"99",
	  "arvlMsg2":"[2]번째 전역 (신길)","arvlMsg3":"신길","bstatnNm":"서울","btrainSttus":"급행","recptnDt":"2026-12-28 09:00:00"},
	 {"subwayId":"1001","trainLineNm":"서울행 - 용산방면","barvlDt":"0","arvlCd":"3","arvlMsg2":"전역 출발",
	  "arvlMsg3":"대방","bstatnNm":"서울","btrainSttus":"일반","recptnDt":"2026-12-28 08:59:00"},
	 {"subwayId":"1001","trainLineNm":"신길행 - 대방방면","barvlDt":"0","arvlCd":"1","arvlMsg2":"노량진 도착",
	  "arvlMsg3":"노량진","bstatnNm":"신길","btrainSttus":"일반","recptnDt":"2026-12-28 09:00:00"},
	 {"subwayId":"1001","trainLineNm":"서울행 - 용산방면","barvlDt":"0","arvlCd":"2","arvlMsg2":"노량진 출발",
	  "arvlMsg3":"노량진","bstatnNm":"서울","btrainSttus":"일반","recptnDt":"2026-12-28 09:00:00"},
	 {"subwayId":"1001","trainLineNm":"청량리행 - 용산방면","barvlDt":"0","arvlCd":"99","arvlMsg2":"[2]번째 전역 (신길)",
	  "arvlMsg3":"신길","bstatnNm":"청량리","btrainSttus":"일반","recptnDt":"2026-12-28 09:00:00"}]}`)
	board := &ArrivalBoard{
		Subway:   &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
		Patterns: loadBoardPatterns(t),
		Now:      func() time.Time { return time.Date(2026, 12, 28, 9, 0, 0, 0, kst) },
	}
	local := Arrival{Seconds: 60, Estimated: true, Destination: "서울", Platform: "1"}
	express := Arrival{Seconds: 200, Estimated: true, Destination: "서울", Express: true, Platform: "3"}

	t.Run("trains_estimated_from_their_location_in_arrival_order", func(t *testing.T) {
		got, err := board.FindNext(context.Background(), "1호선", "노량진(1호선)", "용산", "서울역")
		if want := []Arrival{local, express}; err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("FindNext = %+v, %v; want %+v, nil", got, err, want)
		}
	})
	t.Run("express_not_stopping_at_destination_excluded", func(t *testing.T) {
		got, err := board.FindNext(context.Background(), "1호선", "노량진", "용산", "남영")
		if want := []Arrival{local}; err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("FindNext = %+v, %v; want %+v, nil", got, err, want)
		}
	})
	t.Run("express_reported_as_local_estimated_with_express_time", func(t *testing.T) {
		got, err := board.FindNext(context.Background(), "1호선", "노량진", "용산", "청량리")
		want := []Arrival{{Seconds: 200, Estimated: true, Destination: "청량리", Express: true}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("FindNext = %+v, %v; want %+v, nil", got, err, want)
		}
	})
}
