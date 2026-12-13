package osm

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// RailNode 는 선로 위의 OSM 노드 하나. ID 가 같으면 같은 지점이다(선로끼리 이어지는 곳).
type RailNode struct {
	ID                  int64
	Latitude, Longitude float64
}

// RailWay 는 노선 관계(type=route)에 속한 선로 하나. Reference 는 그 관계의 ref("2", "경의·중앙", "Silim").
type RailWay struct {
	Reference string
	ID        int64
	Nodes     []RailNode
}

// LoadRailWays 는 otp/extract_rail.py 가 만든 CSV(ref, way_id, seq, node_id, lat, lon 헤더, ref·way_id·seq 순 정렬)를 읽는다.
// 파일이 없으면 os.ErrNotExist 를 감싼 오류를 돌려준다.
func LoadRailWays(path string) ([]RailWay, error) {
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
	columns, err := railColumns(header, path)
	if err != nil {
		return nil, err
	}
	var out []RailWay
	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		wayID, err1 := strconv.ParseInt(record[columns["way_id"]], 10, 64)
		nodeID, err2 := strconv.ParseInt(record[columns["node_id"]], 10, 64)
		latitude, err3 := strconv.ParseFloat(record[columns["lat"]], 64)
		longitude, err4 := strconv.ParseFloat(record[columns["lon"]], 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			return nil, fmt.Errorf("%s:%d: 숫자 파싱 실패", path, line)
		}
		reference := strings.TrimSpace(record[columns["ref"]])
		if count := len(out); count == 0 || out[count-1].Reference != reference || out[count-1].ID != wayID {
			out = append(out, RailWay{Reference: reference, ID: wayID})
		}
		way := &out[len(out)-1]
		way.Nodes = append(way.Nodes, RailNode{ID: nodeID, Latitude: latitude, Longitude: longitude})
	}
	return out, nil
}

// railColumns 는 헤더의 열 이름 → 열 번호 표다. 필요한 열이 없으면 오류를 돌려준다.
func railColumns(header []string, path string) (map[string]int, error) {
	columns := map[string]int{}
	for i, name := range header {
		columns[strings.TrimPrefix(strings.TrimSpace(name), "\xef\xbb\xbf")] = i // UTF-8 BOM
	}
	for _, column := range []string{"ref", "way_id", "node_id", "lat", "lon"} {
		if _, ok := columns[column]; !ok {
			return nil, fmt.Errorf("%s: %s 열 없음", path, column)
		}
	}
	return columns, nil
}
