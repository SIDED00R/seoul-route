// gtfsgen: 서울 운영 GTFS 생성기. 입력과 변환 규칙은 docs/gtfs-generator.md.
//
//	gtfsgen fetch             서울 버스 API 응답을 gtfs/cache/ 에 받는다(있으면 건너뜀). 한도에 걸리면 다음 날 다시 실행
//	gtfsgen fetch -budget N   캐시를 두고 기능마다 N건까지 다시 받는다(월간 갱신용)
//	gtfsgen build             캐시와 otp/data 의 경기·인천 버스, 도시철도 자료 → gtfs/out/seoul-gtfs.zip
//
// 키는 .env 의 DATA_GO_KR_KEY. 키·URL 은 출력하지 않는다.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SIDED00R/seoul-route/gtfs/internal/build"
	"github.com/SIDED00R/seoul-route/gtfs/internal/osm"
	"github.com/SIDED00R/seoul-route/gtfs/internal/seoulbus"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gtfsgen fetch [-budget N] | build")
		os.Exit(2)
	}
	root, err := findRepositoryRoot()
	if err != nil {
		fail(err)
	}
	cache := filepath.Join(root, "gtfs", "cache")
	switch os.Args[1] {
	case "fetch":
		flags := flag.NewFlagSet("fetch", flag.ExitOnError)
		budget := flags.Int("budget", 0, "양수면 노선 목록을 새로 받고 정류장·경로를 기능마다 이만큼까지 다시 받는다")
		_ = flags.Parse(os.Args[2:]) // ExitOnError 라 잘못된 인자면 여기서 끝난다
		if *budget < 0 || flags.NArg() > 0 {
			fail(errors.New("사용법: gtfsgen fetch [-budget N] (N 은 양수, 0 이면 캐시 없는 노선만)"))
		}
		key, err := readEnvironmentFileKey(filepath.Join(root, ".env"), "DATA_GO_KR_KEY")
		if err != nil {
			fail(err)
		}
		if *budget > 0 {
			fail(seoulbus.RefreshWithinBudget(seoulbus.New(key, cache), *budget, os.Stdout))
		} else {
			fail(fetch(seoulbus.New(key, cache)))
		}
	case "build":
		fail(buildAll(root, cache))
	default:
		fail(fmt.Errorf("unknown command %q", os.Args[1]))
	}
}

func buildAll(root, cache string) error {
	buses, err := loadBuses(cache)
	if err != nil {
		return err
	}
	data := filepath.Join(root, "otp", "data")
	if buses, err = addAreaBuses(data, buses); err != nil {
		return err
	}
	subway, err := loadPilot(data)
	if err != nil {
		return err
	}
	outputDirectory := filepath.Join(root, "gtfs", "out")
	if err := os.MkdirAll(outputDirectory, 0o755); err != nil {
		return err
	}
	out := filepath.Join(outputDirectory, "seoul-gtfs.zip")
	entrances, stations, err := loadStationNodes(data)
	if err != nil {
		return err
	}
	metro, kricTimetable, err := loadTimetables(data)
	if err != nil {
		return err
	}
	// OSM 노선 선로(otp/osm/extract_rail.py 산출). 없으면 도시철도는 역 사이를 직선으로 잇는다.
	rail, err := osm.LoadRailWays(filepath.Join(data, "rail-ways.csv"))
	if errors.Is(err, os.ErrNotExist) {
		fmt.Println("경고: otp/data/rail-ways.csv 없음 — 도시철도 shape 없이 생성 (cd otp && python -m osm.extract_rail)")
	} else if err != nil {
		return err
	}
	report, err := build.Build(out, buses, subway, entrances, metro, kricTimetable, rail, stations)
	if err != nil {
		return err
	}
	printReport(report, out)
	return nil
}

// findRepositoryRoot 는 실행 위치에서 위로 올라가며 공개 설정 예시(.env.example)가 있는 저장소 루트를 찾는다.
func findRepositoryRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, ".env.example")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("레포 루트(.env.example)를 찾지 못했다")
		}
		directory = parent
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}
