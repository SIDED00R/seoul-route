// Package shops 는 상가 목록(otp/places/fetch_shop_places.py 산출)을 메모리에 올려 이름 부분 일치로 찾는다.
// 카카오 키워드 검색이 찾지 못하는 입력 중인 단어("무교동북" → 무교동북어국집, "스타벅" → 스타벅스)를 메운다.
package shops

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

// minQueryRunes: 부분 일치를 찾는 검색어의 최소 글자 수(공백 제외). 한 글자는 수만 곳에 걸린다.
const minQueryRunes = 2

// Shop 은 상가 한 곳이다. Name 은 상호명과 지점명을 이은 이름이다("스타벅스 무교로점").
type Shop struct {
	ID                  string
	Name                string
	Category            string // 상권업종 소분류명(예: "백반/한정식")
	Address             string // 도로명주소, 없으면 지번주소
	Latitude, Longitude float64
	key                 string // Key(Name): 검색 대상
}

// Index 는 상가 목록이다.
type Index struct{ shops []Shop }

// Len 은 담긴 상가 수.
func (x *Index) Len() int { return len(x.shops) }

// Key 는 비교용 이름이다: 공백을 없애고 소문자로.
func Key(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), "")) }

// New 는 상가 목록으로 색인을 만든다.
func New(list []Shop) *Index {
	index := &Index{shops: make([]Shop, len(list))}
	for i, shop := range list {
		shop.key = Key(shop.Name)
		index.shops[i] = shop
	}
	return index
}

// Load 는 shop-places-seoul.csv(id,name,branch,category,address,lon,lat)를 읽는다.
func Load(path string) (*Index, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: 헤더 없음: %w", path, err)
	}
	want := []string{"id", "name", "branch", "category", "address", "lon", "lat"}
	if strings.Join(header, ",") != strings.Join(want, ",") {
		return nil, fmt.Errorf("%s: 헤더 %v, 기대 %v", path, header, want)
	}
	var list []Shop
	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		longitude, errX := strconv.ParseFloat(record[5], 64)
		latitude, errY := strconv.ParseFloat(record[6], 64)
		if errX != nil || errY != nil {
			return nil, fmt.Errorf("%s:%d: 좌표 %q,%q", path, line, record[5], record[6])
		}
		name := record[1]
		if record[2] != "" {
			name += " " + record[2]
		}
		list = append(list,
			Shop{ID: record[0], Name: name, Category: record[3], Address: record[4], Latitude: latitude, Longitude: longitude})
	}
	return New(list), nil
}

// Match 는 검색 결과 한 곳과 기준 위치에서의 직선거리(m, 위치가 없으면 0)다.
type Match struct {
	Shop
	DistanceMeters float64
}

type searchHit struct {
	i      int
	prefix bool
	meters float64
}

// Search 는 이름(공백·대소문자 무시)이 query 를 품은 상가를 최대 limit 곳 돌려준다. 이름이 query 로 시작하는 곳이
// 먼저이고, 그 안에서 located 면 (latitude, longitude) 에서 가까운 순, 아니면 이름이 짧은 순이다.
// query 가 minQueryRunes 글자보다 짧으면 nil.
func (x *Index) Search(query string, latitude, longitude float64, located bool, limit int) []Match {
	key := Key(query)
	if utf8.RuneCountInString(key) < minQueryRunes {
		return nil
	}
	var hits []searchHit
	for i := range x.shops {
		shop := &x.shops[i]
		if !strings.Contains(shop.key, key) {
			continue
		}
		hit := searchHit{i: i, prefix: strings.HasPrefix(shop.key, key)}
		if located {
			hit.meters = geo.DistanceMeters(latitude, longitude, shop.Latitude, shop.Longitude)
		}
		hits = append(hits, hit)
	}
	sort.Slice(hits, func(first, second int) bool {
		firstHit, secondHit := hits[first], hits[second]
		if firstHit.prefix != secondHit.prefix {
			return firstHit.prefix
		}
		if located && firstHit.meters != secondHit.meters {
			return firstHit.meters < secondHit.meters
		}
		firstLength, secondLength := utf8.RuneCountInString(x.shops[firstHit.i].key),
			utf8.RuneCountInString(x.shops[secondHit.i].key)
		if firstLength != secondLength {
			return firstLength < secondLength
		}
		return firstHit.i < secondHit.i
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Match, len(hits))
	for j, hit := range hits {
		out[j] = Match{Shop: x.shops[hit.i], DistanceMeters: hit.meters}
	}
	return out
}
