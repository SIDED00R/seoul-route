// Package popularplaces 는 알려진 장소 이름(otp/places/extract_popular_places.py 산출)으로 입력 중인 검색어를 완성한다.
// 카카오 키워드 검색은 덜 친 단어를 찾지 못한다("타임스퀘" → 0건, 실측).
package popularplaces

import (
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Place 는 장소 이름과 인지도 점수다. 점수는 클수록 잘 알려진 곳이다.
type Place struct {
	Name  string
	Score int
}

type entry struct {
	Place
	keystrokes string
}

// Index 는 자판을 누른 순서로 정렬한 장소 이름 목록이다.
type Index struct{ entries []entry }

// New 는 장소 목록으로 색인을 만든다.
func New(list []Place) *Index {
	index := &Index{entries: make([]entry, len(list))}
	for i, place := range list {
		index.entries[i] = entry{Place: place, keystrokes: toKeystrokes(place.Name)}
	}
	sort.Slice(index.entries, func(first, second int) bool {
		return index.entries[first].keystrokes < index.entries[second].keystrokes
	})
	return index
}

// Load 는 popular-places.csv(name,score)를 읽는다.
func Load(path string) (*Index, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(records) == 0 || strings.Join(records[0], ",") != "name,score" {
		return nil, fmt.Errorf("%s: 헤더가 name,score 가 아님", path)
	}
	list := make([]Place, 0, len(records)-1)
	for i, record := range records[1:] {
		score, err := strconv.Atoi(record[1])
		if err != nil {
			return nil, fmt.Errorf("%s:%d: 점수 %q", path, i+2, record[1])
		}
		list = append(list, Place{Name: record[0], Score: score})
	}
	return New(list), nil
}

// Len 은 담긴 장소 수.
func (x *Index) Len() int { return len(x.entries) }

// Complete 는 query 로 시작하는 장소를 점수가 높은 순으로 최대 limit 곳 돌려준다. exactScore 는 이름이 query 와 같은 장소의
// 점수이고(없으면 0) 그 장소는 결과에 넣지 않는다.
func (x *Index) Complete(query string, limit int) (completions []Place, exactScore int) {
	typed := toKeystrokes(query)
	if typed == "" {
		return nil, 0
	}
	start := sort.Search(len(x.entries), func(i int) bool { return x.entries[i].keystrokes >= typed })
	for _, candidate := range x.entries[start:] {
		if !strings.HasPrefix(candidate.keystrokes, typed) {
			break
		}
		if candidate.keystrokes == typed {
			exactScore = max(exactScore, candidate.Score)
			continue
		}
		completions = append(completions, candidate.Place)
	}
	sort.SliceStable(completions, func(first, second int) bool {
		return completions[first].Score > completions[second].Score
	})
	return completions[:min(limit, len(completions))], exactScore
}
