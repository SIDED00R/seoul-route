package otp

import (
	"fmt"
	"testing"
)

// subwayLeg 는 from 에서 타서 첫 중간 정차가 next 인 대중교통 leg 하나짜리 node JSON 이다.
func subwayLeg(route, from, next, headsign string) string {
	return fmt.Sprintf(`{"legs":[{"mode":"SUBWAY","transitLeg":true,"headsign":%q,"route":{"shortName":%q},
	 "from":{"name":%q},"to":{"name":"종점"},"intermediatePlaces":[{"name":%q}]}]}`, headsign, route, from, next)
}

func TestLine2Headsign(t *testing.T) {
	cases := []struct {
		name, route, from, next, headsign, want string
	}{
		// 개편안 보도 예시: 왕십리에서 충정로 쪽은 "시청, 홍대입구", 반대편은 "잠실, 강남"
		{"outer_loop_seongsu_bound_names_next_two_majors", "2호선", "왕십리(2호선)", "상왕십리", "성수",
			"외선순환 시청·홍대입구"},
		{"inner_loop_seongsu_bound_names_next_two_majors", "2호선", "왕십리(2호선)", "한양대", "성수", "내선순환 잠실·강남"},
		// 순서표 끝을 넘어간다(충정로→시청, 시청→충정로)
		{"inner_loop_wraps_past_end_of_station_order", "2호선", "충정로(2호선)", "시청(2호선)", "성수", "내선순환 시청·왕십리"},
		{"outer_loop_wraps_past_start_of_station_order", "2호선", "시청(2호선)", "충정로", "성수", "외선순환 홍대입구·신도림"},
		{"station_name_with_two_parentheses_matched", "2호선", "종합운동장(잠실)(2호선)", "삼성", "성수", "내선순환 강남·신도림"},
		// 성수행이 아닌 본선 열차(단축·막차)는 방향 + 종착역
		{"inner_loop_short_turn_names_terminal", "2호선", "강남(2호선)", "교대(2호선)", "서울대입구", "내선순환 서울대입구"},
		{"outer_loop_short_turn_names_terminal", "2호선", "홍대입구(2호선)", "합정(2호선)", "신도림", "외선순환 신도림"},
		// 지선·이웃이 아닌 역·다른 노선은 원래 행선지
		{"next_stop_off_main_loop_keeps_headsign", "2호선", "성수(2호선)", "용답", "신설동", "신설동"},
		{"non_adjacent_stops_keep_headsign", "2호선", "시청(2호선)", "을지로3가", "성수", "성수"},
		{"other_line_keeps_headsign", "인천2호선", "시청", "충정로", "운연", "운연"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := planItinerary(t, subwayLeg(testCase.route, testCase.from, testCase.next, testCase.headsign)).Legs[0].Headsign
			if got != testCase.want {
				t.Errorf("Headsign = %q, want %q", got, testCase.want)
			}
		})
	}
}
