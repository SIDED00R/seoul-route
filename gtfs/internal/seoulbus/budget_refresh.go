package seoulbus

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
)

// RefreshWithinBudget 은 월간 갱신용 받기다(gtfsgen fetch -budget). 서울시 노선정보조회는 상세기능마다 하루 1,000건이라
// (공공데이터포털) 노선 1,354개를 하루에 다 받지 못한다. 캐시는 그대로 두고 노선 목록은 새로 받은 뒤, 정류장·경로를 따로 새
// 노선 → 가장 오래 받은 노선 순으로 budget 건까지 다시 받는다. 첫 패스는 실패한 노선 수만큼 건수를 남겨 두고 멈춰 그 몫으로
// 한 번 더 받고, 그래도 실패하면 이전 파일을 그대로 쓴다(새 노선이면 파일이 없어 build 가 경고한다). 진행은 out 에 쓰고,
// 끝까지 실패한 노선은 fetch 와 같은 "  <노선>(<id>): <오류>"·"  <노선>(<id>) 경로: <오류>" 줄로 남는다
// (deploy/refresh/checks.py 가 센다).
func RefreshWithinBudget(client *Client, budget int, out io.Writer) error {
	client.Refetch = true
	routes, err := client.AllRoutes()
	if err != nil {
		return err
	}
	ids := make([]string, len(routes))
	names := map[string]string{}
	for i, route := range routes {
		ids[i] = route.ID
		names[route.ID] = route.Name
	}
	fmt.Fprintf(out, "노선 %d개, 정류장·경로를 기능마다 %d건까지 다시 받음\n", len(routes), budget)
	kinds := []refetchKind{
		{"정류장", "stops_", "", func(id string) error { _, err := client.StopsByRoute(id); return err }},
		{"경로", "path_", " 경로", func(id string) error { _, err := client.RoutePath(id); return err }},
	}
	for _, kind := range kinds {
		if err := refetch(client, kind, ids, names, budget, out); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "fetch 완료")
	return nil
}

// refetchKind 는 다시 받을 상세기능 하나(정류장 또는 경로)다.
type refetchKind struct {
	label, prefix, suffix string
	call                  func(id string) error
}

// refetch 는 상세기능 kind 를 새 노선 → 가장 오래 받은 노선 순으로 budget 건까지 다시 받고 끝까지 실패한 노선을 출력한다.
func refetch(
	client *Client, kind refetchKind, ids []string, names map[string]string, budget int, out io.Writer,
) error {
	cachedAt := func(id string) (time.Time, bool) { return client.CachedAt(kind.prefix + id + ".json") }
	calls, added := 0, 0
	var failed []string
	errs := map[string]error{}
	for _, id := range refreshOrder(ids, cachedAt) {
		if calls+len(failed) >= budget {
			break
		}
		if _, ok := cachedAt(id); !ok {
			added++
		}
		calls++
		if err := kind.call(id); err != nil {
			if errors.Is(err, ErrQuota) {
				fmt.Fprintf(out, "한도 도달: %s %d건째에서 멈춤\n", kind.label, calls)
				return err
			}
			failed = append(failed, id)
			errs[id] = err
		}
	}
	left, calls, err := retryFailed(kind, failed, calls, budget, errs, out)
	if err != nil {
		return err
	}
	for _, id := range left {
		fmt.Fprintf(out, "  %s(%s)%s: %v\n", names[id], id, kind.suffix, errs[id])
	}
	fmt.Fprintf(out, "%s %d건 조회(새 노선 %d개), 실패 %d개\n", kind.label, calls, added, len(left))
	return nil
}

// retryFailed 는 첫 패스에서 실패한 노선을 budget 이 남은 만큼 한 번 더 받는다. 끝까지 실패한 노선과 누적 호출 수를
// 돌려주고, 그 오류를 errs 에 적는다.
func retryFailed(
	kind refetchKind, failed []string, calls, budget int, errs map[string]error, out io.Writer,
) (left []string, total int, err error) {
	for _, id := range failed {
		if calls >= budget { // 첫 패스의 마지막 호출이 실패하면 남긴 몫이 하나 모자란다
			left = append(left, id)
			continue
		}
		calls++
		if err := kind.call(id); err != nil {
			if errors.Is(err, ErrQuota) {
				fmt.Fprintf(out, "한도 도달: %s %d건째에서 멈춤\n", kind.label, calls)
				return nil, calls, err
			}
			left = append(left, id)
			errs[id] = err
		}
	}
	return left, calls, nil
}

// refreshOrder 는 다시 받을 순서다. 캐시가 없는 노선(새 노선)을 ID 순으로 먼저, 그다음 가장 오래 받은 노선부터(같은
// 시각이면 ID 순). cachedAt 은 노선의 캐시 파일을 받은 시각(없으면 false)이다. 몇 개를 받을지는 호출자가 정한다.
func refreshOrder(ids []string, cachedAt func(id string) (time.Time, bool)) []string {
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
	for _, entry := range old {
		out = append(out, entry.id)
	}
	return out
}
