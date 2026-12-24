package build

import (
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

func TestHolidayCalendarDates(t *testing.T) {
	dates := buildHolidayCalendarDates(t)
	// 2026-10-05 는 개천절 대체공휴일(월).
	t.Run("weekday_holiday_swaps_weekday_for_holiday_and_satsun", func(t *testing.T) {
		checkHolidayCalendarDatesWeekdayHolidaySwaps(t, dates)
	})
	// 2026-10-03 은 개천절(토). SATSUN 은 토요일에 이미 다녀 넣지 않는다.
	t.Run("saturday_holiday_swaps_saturday_for_holiday", func(t *testing.T) {
		checkHolidayCalendarDatesSaturdayHolidaySwaps(t, dates)
	})
	// 2026-03-01 은 삼일절(일).
	t.Run("sunday_holiday_unchanged", func(t *testing.T) {
		checkHolidayCalendarDatesSundayHolidayUnchanged(t, dates)
	})
	t.Run("without_satsun_service_writes_no_satsun_rows", checkHolidayCalendarDatesWithoutSaturdaySundayWritesNoRows)
}

func buildHolidayCalendarDates(t *testing.T) string {
	// 경의중앙선은 토요일 시각표가 없어 SATSUN service 가 생긴다.
	timetable := &kric.Timetable{
		Lines: map[string]*kric.Line{"KJ": {Operator: "KR", Name: "경의중앙", Stations: []kric.Station{
			{Code: "K110", Name: "용산", Order: 1, Latitude: 37.5299, Longitude: 126.9648},
			{Code: "K111", Name: "이촌", Order: 2, Latitude: 37.5225, Longitude: 126.9738}}}},
		Trains: []kric.Train{{Line: "KJ", Day: "8", Number: "K5003", Terminal: "K111", Stops: []kric.StopTime{
			{Code: "K110", Departure: "05:01:00"}, {Code: "K111", Arrival: "05:04:00"}}}},
	}
	out, _ := buildZip(t, inputs{subway: pilotLines(), kric: timetable})
	return zipText(t, out, "calendar_dates.txt")
}

func checkHolidayCalendarDatesWeekdayHolidaySwaps(t *testing.T, dates string) {
	want := `
WEEKDAY,20261005,2
SUN,20261005,1
SATSUN,20261005,1
`
	if !strings.Contains(dates, want) {
		t.Errorf("calendar_dates = %q, want rows %q", dates, want)
	}
}

func checkHolidayCalendarDatesSaturdayHolidaySwaps(t *testing.T, dates string) {
	want := `
SAT,20261003,2
SUN,20261003,1
WEEKDAY,20261005,2
`
	if !strings.Contains(dates, want) {
		t.Errorf("calendar_dates = %q, want rows %q", dates, want)
	}
}

func checkHolidayCalendarDatesSundayHolidayUnchanged(t *testing.T, dates string) {
	if strings.Contains(dates, ",20260301,") {
		t.Errorf("calendar_dates = %q, want no rows for 20260301", dates)
	}
}

func checkHolidayCalendarDatesWithoutSaturdaySundayWritesNoRows(t *testing.T) {
	out, _ := buildZip(t, inputs{subway: &ktdb.Subway{}, metro: &seoulmetro.Timetable{}})
	dates := zipText(t, out, "calendar_dates.txt")
	want := `
WEEKDAY,20261005,2
SUN,20261005,1
WEEKDAY,20261009,2
`
	if !strings.Contains(dates, want) {
		t.Errorf("calendar_dates = %q, want rows %q", dates, want)
	}
}
