package realtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"testing"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
)

// 실시간 API 는 역 이름이 글자까지 같아야 열차를 준다. 다르면 오류 없이 0건이라 겉으로 드러나지 않는다.
func TestSubwayETAUsesAPIStationNames(t *testing.T) {
	for _, test := range []struct {
		name                      string
		leg                       otp.Leg
		apiStation, trainLineName string
		subwayID                  string
	}{
		{"boarding_station_with_side_name", otp.Leg{Route: "서울5호선", FromName: "군자(5호선)", NextStop: "아차산(5호선)"},
			"군자(능동)", "하남검단산행 - 아차산(어린이대공원후문)방면", "1005"},
		{"next_station_with_old_name", otp.Leg{Route: "서울7호선", FromName: "청담(7호선)", NextStop: "자양(7호선)"},
			"청담", "장암행 - 뚝섬유원지방면", "1007"},
		{"next_station_differs_from_api_station_name", otp.Leg{Route: "GTX-A", FromName: "연신내", NextStop: "서울"},
			"연신내", "서울역행 - 서울방면", "1032"},
		{"same_name_on_both_sides", otp.Leg{Route: "서울2호선", FromName: "신촌(2호선)", NextStop: "이대(2호선)"},
			"신촌", "성수행 - 이대방면", "1002"},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if path.Base(r.URL.Path) != test.apiStation {
					w.Write([]byte(`{"status":500,"code":"INFO-200","message":"해당하는 데이터가 없습니다."}`))
					return
				}
				fmt.Fprintf(w, `{"realtimeArrivalList":[{"subwayId":%q,"trainLineNm":%q,"barvlDt":"180","arvlCd":"99"}]}`,
					test.subwayID, test.trainLineName)
			}))
			defer upstream.Close()
			corrector := &Corrector{Subway: &SubwayClient{Key: "s", HTTP: upstream.Client(), Base: upstream.URL},
				Patterns: &railpattern.Index{},
				Now:      time.Now}
			if got := corrector.subwayETA(context.Background(), test.leg); !reflect.DeepEqual(got, []int{180}) {
				t.Errorf("subwayETA = %v, want [180]", got)
			}
		})
	}
}
