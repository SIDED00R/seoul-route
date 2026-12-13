// Package osm 은 otp/extract_entrances.py 가 OSM 에서 뽑은 지하철 출입구 CSV 를 읽는다.
package osm

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Entrance 는 OSM railway=subway_entrance 노드 하나. Reference 는 출구 번호("3", "5-1"), 없으면 빈 문자열.
type Entrance struct {
	Latitude, Longitude float64
	Reference           string
	Name                string
}

// LoadEntrances 는 CSV(lat, lon, ref, name 헤더)를 읽는다. 파일이 없으면 os.ErrNotExist 를 감싼 오류를 돌려준다.
func LoadEntrances(path string) ([]Entrance, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: 헤더 없음: %w", path, err)
	}
	columns := map[string]int{}
	for i, name := range header {
		columns[strings.TrimPrefix(strings.TrimSpace(name), "\xef\xbb\xbf")] = i // UTF-8 BOM
	}
	for _, column := range []string{"lat", "lon", "ref", "name"} {
		if _, ok := columns[column]; !ok {
			return nil, fmt.Errorf("%s: %s 열 없음", path, column)
		}
	}
	var out []Entrance
	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		latitude, err1 := strconv.ParseFloat(record[columns["lat"]], 64)
		longitude, err2 := strconv.ParseFloat(record[columns["lon"]], 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%s:%d: 좌표 파싱 실패", path, line)
		}
		out = append(out, Entrance{Latitude: latitude, Longitude: longitude,
			Reference: strings.TrimSpace(record[columns["ref"]]), Name: strings.TrimSpace(record[columns["name"]])})
	}
	return out, nil
}
