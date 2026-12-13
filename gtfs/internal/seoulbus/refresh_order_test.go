package seoulbus

import (
	"reflect"
	"testing"
	"time"
)

func TestRefreshOrder(t *testing.T) {
	t.Run("new_routes_first_then_oldest_with_id_tiebreak", func(t *testing.T) {
		base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		at := map[string]time.Time{
			"10": base.Add(3 * time.Hour),
			"20": base.Add(1 * time.Hour),
			"30": base.Add(2 * time.Hour),
			"40": base.Add(1 * time.Hour),
		}
		cachedAt := func(id string) (time.Time, bool) { value, ok := at[id]; return value, ok }
		got := RefreshOrder([]string{"30", "99", "10", "50", "20", "40"}, cachedAt)
		if want := []string{"50", "99", "20", "40", "30", "10"}; !reflect.DeepEqual(got, want) {
			t.Errorf("RefreshOrder = %v, want %v", got, want)
		}
	})
}
