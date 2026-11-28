package osm

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Station 은 OSM 도시철도·철도 역 노드(railway=station·halt) 하나(otp/extract_stations.py 산출).
type Station struct {
	Lat, Lon float64
	Name     string
}

// LoadStations 는 CSV(lat, lon, name 헤더)를 읽는다. 파일이 없으면 os.ErrNotExist 를 감싼 오류를 돌려준다.
func LoadStations(path string) ([]Station, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: 헤더 없음: %w", path, err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimPrefix(strings.TrimSpace(h), "\xef\xbb\xbf")] = i // UTF-8 BOM
	}
	for _, k := range []string{"lat", "lon", "name"} {
		if _, ok := col[k]; !ok {
			return nil, fmt.Errorf("%s: %s 열 없음", path, k)
		}
	}
	var out []Station
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		lat, err1 := strconv.ParseFloat(rec[col["lat"]], 64)
		lon, err2 := strconv.ParseFloat(rec[col["lon"]], 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%s:%d: 좌표 파싱 실패", path, line)
		}
		out = append(out, Station{Lat: lat, Lon: lon, Name: strings.TrimSpace(rec[col["name"]])})
	}
	return out, nil
}
