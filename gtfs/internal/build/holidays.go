package build

import (
	"fmt"
	"time"
)

// koreanHolidays: 관공서 공휴일(대체공휴일·선거일 포함), YYYYMMDD. 근거는 「공휴일에 관한 법률」·「관공서의 공휴일에 관한 규정」이다.
// 음력 공휴일·대체공휴일·선거일이 해마다 달라 목록으로 둔다. 매년 말 다음 해 목록을 더하고, 임시공휴일이 지정되면 그때 더한다.
// deploy/refresh/checks.py 의 parse_holidays 가 이 파일을 텍스트로 읽어 따옴표 속 YYYYMMDD 를 찾는다.
var koreanHolidays = []string{
	"20260101", "20260216", "20260217", "20260218", "20260301", "20260302", "20260501", "20260505", "20260524",
	"20260525", "20260603", "20260606", "20260717", "20260815", "20260817", "20260924", "20260925", "20260926",
	"20261003", "20261005", "20261009", "20261225",
	"20270101", "20270206", "20270207", "20270208", "20270209", "20270301", "20270501", "20270503", "20270505",
	"20270513", "20270606", "20270717", "20270719", "20270815", "20270816", "20270914", "20270915", "20270916",
	"20271003", "20271004", "20271009", "20271011", "20271225", "20271227",
	"20280101", "20280126", "20280127", "20280128", "20280301", "20280412", "20280501", "20280502", "20280505",
	"20280606", "20280717", "20280815", "20281002", "20281003", "20281004", "20281005", "20281009", "20281225",
}

// holidayCalendarDates 는 공휴일에 휴일 시각표로 다니게 하는 calendar_dates 행(service_id, date, exception_type 1=추가·2=제외)이다.
// 서울교통공사 시각표 구분이 평일·토요일·"일요일 및 공휴일"이라, 그날의 service 를 빼고 SUN 을 넣는다(needsSaturdaySunday 면
// 평일 공휴일에 SATSUN 도 넣는다. 토요일에는 이미 운행한다). 버스·파일럿(ALL)은 요일 구분이 없어 그대로다. 목록에 날짜가 아닌 값이 있으면 오류다.
func holidayCalendarDates(needsSaturdaySunday bool) ([][]string, error) {
	var rows [][]string
	for _, day := range koreanHolidays {
		date, err := time.Parse("20060102", day)
		if err != nil {
			return nil, fmt.Errorf("koreanHolidays 의 %q 를 날짜로 읽지 못함: %w", day, err)
		}
		if day < serviceStart || day > serviceEnd {
			continue
		}
		switch date.Weekday() {
		case time.Sunday:
		case time.Saturday:
			rows = append(rows, []string{"SAT", day, "2"}, []string{"SUN", day, "1"})
		default:
			rows = append(rows, []string{"WEEKDAY", day, "2"}, []string{"SUN", day, "1"})
			if needsSaturdaySunday {
				rows = append(rows, []string{"SATSUN", day, "1"})
			}
		}
	}
	return rows, nil
}
