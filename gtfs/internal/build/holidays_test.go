package build

import (
	"strings"
	"testing"

	"github.com/SIDED00R/seoul-route/gtfs/internal/kric"
	"github.com/SIDED00R/seoul-route/gtfs/internal/ktdb"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulmetro"
)

func TestHolidayCalendarDates(t *testing.T) {
	// 경의중앙선은 토요일 시각표가 없어 SATSUN service 가 생긴다.
	timetable := &kric.Timetable{
		Lines: map[string]*kric.Line{"KJ": {Operator: "KR", Name: "경의중앙", Stations: []kric.Station{
			{Code: "K110", Name: "용산", Order: 1, Latitude: 37.5299, Longitude: 126.9648},
			{Code: "K111", Name: "이촌", Order: 2, Latitude: 37.5225, Longitude: 126.9738}}}},
		Trains: []kric.Train{{Line: "KJ", Day: "8", No: "K5003", Terminal: "K111", Stops: []kric.StopTime{
			{Code: "K110", Departure: "05:01:00"}, {Code: "K111", Arrival: "05:04:00"}}}},
	}
	out, _ := buildZip(t, inputs{subway: pilotLines(), kric: timetable})
	dates := zipText(t, out, "calendar_dates.txt")
	// 2026-10-05 는 개천절 대체공휴일(월).
	t.Run("weekday_holiday_swaps_weekday_for_holiday_and_satsun", func(t *testing.T) {
		want := `
WEEKDAY,20261005,2
SUN,20261005,1
SATSUN,20261005,1
`
		if !strings.Contains(dates, want) {
			t.Errorf("calendar_dates = %q, want rows %q", dates, want)
		}
	})
	// 2026-10-03 은 개천절(토). SATSUN 은 토요일에 이미 다녀 넣지 않는다.
	t.Run("saturday_holiday_swaps_saturday_for_holiday", func(t *testing.T) {
		want := `
SAT,20261003,2
SUN,20261003,1
WEEKDAY,20261005,2
`
		if !strings.Contains(dates, want) {
			t.Errorf("calendar_dates = %q, want rows %q", dates, want)
		}
	})
	// 2026-03-01 은 삼일절(일).
	t.Run("sunday_holiday_unchanged", func(t *testing.T) {
		if strings.Contains(dates, ",20260301,") {
			t.Errorf("calendar_dates = %q, want no rows for 20260301", dates)
		}
	})
	t.Run("without_satsun_service_writes_no_satsun_rows", func(t *testing.T) {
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
	})
}
