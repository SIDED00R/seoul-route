package osm

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Station 은 OSM 도시철도·철도 역 노드(railway=station·halt) 하나(otp/osm/extract_stations.py 산출).
type Station struct {
	Latitude, Longitude float64
	Name                string
}

// LoadStations 는 CSV(lat, lon, name 헤더)를 읽는다. 파일이 없으면 os.ErrNotExist 를 감싼 오류를 돌려준다.
func LoadStations(path string) ([]Station, error) {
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
	for _, column := range []string{"lat", "lon", "name"} {
		if _, ok := columns[column]; !ok {
			return nil, fmt.Errorf("%s: %s 열 없음", path, column)
		}
	}
	var out []Station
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
		out = append(out, Station{Latitude: latitude, Longitude: longitude, Name: strings.TrimSpace(record[columns["name"]])})
	}
	return out, nil
}
