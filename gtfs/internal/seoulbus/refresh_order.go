package seoulbus

import (
	"sort"
	"time"
)

// RefreshOrder 는 다시 받을 노선을 고른다. 캐시가 없는 노선(새 노선)을 ID 순으로 먼저, 그다음 가장 오래 받은 노선부터
// budget 개까지. cachedAt 은 노선의 캐시 파일을 받은 시각(없으면 false)이다.
func RefreshOrder(ids []string, cachedAt func(id string) (time.Time, bool), budget int) []string {
	type cached struct {
		id string
		at time.Time
	}
	var missing []string
	var old []cached
	for _, id := range ids {
		if at, ok := cachedAt(id); ok {
			old = append(old, cached{id, at})
		} else {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	sort.Slice(old, func(i, j int) bool {
		if !old[i].at.Equal(old[j].at) {
			return old[i].at.Before(old[j].at)
		}
		return old[i].id < old[j].id
	})
	out := missing
	for _, c := range old {
		out = append(out, c.id)
	}
	if len(out) > budget {
		out = out[:budget]
	}
	return out
}
