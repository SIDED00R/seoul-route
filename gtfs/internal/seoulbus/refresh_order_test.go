package seoulbus

import (
	"reflect"
	"testing"
	"time"
)

// 새 노선(캐시 없음)을 ID 순으로 먼저, 그다음 오래 받은 순(같은 시각이면 ID 순)이다.
func TestRefreshOrder(t *testing.T) {
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	at := map[string]time.Time{
		"10": base.Add(3 * time.Hour),
		"20": base.Add(1 * time.Hour),
		"30": base.Add(2 * time.Hour),
		"40": base.Add(1 * time.Hour),
	}
	cachedAt := func(id string) (time.Time, bool) { v, ok := at[id]; return v, ok }
	ids := []string{"30", "99", "10", "50", "20", "40"}
	if got := RefreshOrder(ids, cachedAt); !reflect.DeepEqual(got, []string{"50", "99", "20", "40", "30", "10"}) {
		t.Errorf("순서=%v", got)
	}
}
