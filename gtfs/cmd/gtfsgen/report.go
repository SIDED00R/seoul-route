package main

import (
	"fmt"
	"strings"

	"github.com/SIDED00R/seoul-route/gtfs/internal/build"
)

func printReport(report *build.Report, out string) {
	skipped := 0
	for _, routeReport := range report.Routes {
		if routeReport.Skipped != "" {
			skipped++
			fmt.Printf("  제외 %s(%s): %s\n", routeReport.Name, routeReport.RouteID, routeReport.Skipped)
		}
	}
	// "버스 노선 N" 과 "출입구 N(" 은 deploy/refresh/checks.py 의 parse_build_counts 가 읽는다.
	fmt.Printf(
		"버스 노선 %d (제외 %d), 정류장 %d | 도시철도 파일럿 trip %d(시각표로 대체 %d), 시각표 trip %d(빠진 정차 %d, "+
			"빠진 열차 %d, 이름으로 찾은 정차 %d, 시각 역행으로 뺀 열차 %d, 급행 통과역 %d, 시각 없는 정차 %d, "+
			"회송 열차 %d), 역 %d, 출입구 %d(OSM 출입구 붙은 역 %d, 승강장 좌표 폴백 %d, 출입구 통로 없는 승강장 %d, OSM 역 노드를 중심으로 쓴 승강장 %d), "+
			"통로 %d(부모역이 갈려 빠진 환승 %d, 거리 상한으로 뺀 쌍 %d) | 레일포털 노선 %d, trip %d(빠진 정차 %d, 빠진 열차 %d, "+
			"좌표로 붙인 역 %d, 시각 역행으로 뺀 열차 %d, 중복 행 %d, 급행 통과역 %d) | shape 버스 %d(없는 방향 %d), 도시철도 %d(선로를 못 찾은 "+
			"역 간 구간 %d, shape 없는 trip %d) → %s\n",
		report.BusRouteCount, skipped, report.BusStopCount, report.SubwayTripCount, report.PilotTripsReplacedCount,
		report.MetroTripCount, report.MetroSkippedStopCount, report.MetroSkippedTripCount,
		report.MetroNameMatchedCount, report.MetroNonMonotonicCount, report.MetroPassingCount,
		report.MetroNoTimeCount, report.MetroDeadheadCount, report.SubwayStopCount,
		report.EntranceCount, report.RealEntranceStationCount, report.FallbackEntranceStationCount,
		report.NoEntrancePlatformCount, report.StationCenterCount,
		report.PathwayCount, report.UnpairedTransferCount, report.FarPairCount,
		report.KRICLineCount, report.KRICTripCount, report.KRICSkippedStopCount, report.KRICSkippedTripCount,
		report.KRICNearestMatchedCount, report.KRICNonMonotonicCount, report.KRICDuplicateRowCount, report.KRICPassingCount,
		report.BusShapeCount, report.BusNoShapeDirectionCount,
		report.RailShapeCount, report.RailStraightHopCount, report.RailNoShapeTripCount, out,
	)
	printStationChanges(report)
	fmt.Printf("출입구 통로 평균: 승강장 좌표까지 직선 %.1fm, 통로 거리 %.1fm(어긋나면 platform_center.go 평균 걷기 상수 재보정)\n",
		report.EntranceStraightMeanMeters, report.EntranceWalkMeanMeters)
	fmt.Printf(
		"버스 승하차 불가 정차 %d(가상·미정차, 방향마다 셈) | 정류장별 실제 첫차·막차로 운행 시간대를 좁힌 방향 %d | "+
			"시간대가 남지 않아 뺀 방향 %d | 구간속도가 낮아 폴백 속도로 계산한 구간 %d | 구간속도가 상한을 넘어 상한으로 계산한 구간 %d\n",
		report.BusNoBoardingStopCount, report.BusNarrowedDirectionCount, report.BusNoServiceDirectionCount,
		report.BusSlowSectionCount, report.BusCappedSectionCount,
	)
	fmt.Printf("순환 회차역(2호선 성수·6호선 응암) 이어 타기 trip 쌍 %d(block %d) | 이어지는 출발이 없는 회차역 도착 %d\n",
		report.LoopLinkCount, report.LoopBlockCount, report.LoopUnpairedCount)
}

// printStationChanges 의 문구 중 환승역 줄을 뺀 셋은 deploy/refresh/checks.py 의 find_station_changes·find_unplaced_stations 가
// 읽는다.
func printStationChanges(report *build.Report) {
	printStations("시각표에서 새로 넣은 역", report.NewStations)
	printStations("시각표 이름으로 고친 역", report.RenamedStations)
	printStations("환승역이라 이름을 그대로 둔 역", report.KeptStationNames)
	printStations("경고: 위치를 몰라 넣지 못한 역", report.UnplacedStations)
}

func printStations(label string, names []string) {
	if len(names) > 0 {
		fmt.Printf("%s %d곳: %s\n", label, len(names), strings.Join(names, ", "))
	}
}
