"""checks 검증. 실행: cd deploy/refresh && python -m unittest discover tests"""

import unittest
from datetime import date

import checks
from run_record import RefreshError

_GTFS_REPORT = (
    "정류장 캐시 없는 노선 3개(빠짐)\n"
    "버스 노선 1237 (제외 117), 정류장 18136 | 도시철도 파일럿 trip 8684, 역 762, 출입구 2470(역에 못 붙임 0)\n"
)
_GRAPH_LOG = "12:00:00 INFO (GraphBuilder.java:305) Transit built. |Stops|=18,898 |Patterns|=2,940\n"
_LAST_SUCCESS = {"busRoutes": 1000, "entrances": 1000, "stops": 1000}


class BuildCountsTest(unittest.TestCase):
    def test_parse_build_counts_real_log_lines_reads_all_numbers(self):
        self.assertEqual(checks.parse_build_counts(_GTFS_REPORT, _GRAPH_LOG), checks.BuildCounts(1237, 2470, 18898))

    def test_parse_build_counts_missing_stops_raises(self):
        with self.assertRaises(RefreshError):
            checks.parse_build_counts(_GTFS_REPORT, "그래프 로그 형식이 바뀜")

    def test_check_count_drop_at_limits_passes(self):
        checks.check_count_drop(checks.BuildCounts(900, 950, 950), _LAST_SUCCESS)

    def test_check_count_drop_bus_routes_below_limit_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_count_drop(checks.BuildCounts(899, 950, 950), _LAST_SUCCESS)

    def test_check_count_drop_entrances_below_limit_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_count_drop(checks.BuildCounts(900, 949, 950), _LAST_SUCCESS)

    def test_check_count_drop_stops_below_limit_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_count_drop(checks.BuildCounts(900, 950, 949), _LAST_SUCCESS)


class AccuracyTest(unittest.TestCase):
    def test_check_accuracy_three_mismatches_passes(self):
        summary = "OD 20쌍, 유효 20. 우리 쪽은 …\n- ODsay 1순위 수단열이 우리 상위 3개 안: 17/20 (85%)\n"
        self.assertEqual(checks.check_accuracy(summary), "OD 20 유효 20, 상위 3개 일치 17/20")

    def test_check_accuracy_four_mismatches_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_accuracy("OD 20쌍, 유효 20. 상위 3개 안: 16/20")

    def test_check_accuracy_pair_without_route_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_accuracy("OD 20쌍, 유효 19. 상위 3개 안: 19/19")

    def test_check_accuracy_missing_match_line_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_accuracy("OD 20쌍, 유효 20.")


class LogLineTest(unittest.TestCase):
    def test_count_failed_bus_lookups_counts_only_failure_lines(self):
        log_text = (
            "노선 1354개, 정류장·경로를 기능마다 950건까지 다시 받음\n"
            "  402(100100063): HTTP 401\n"
            "  402(100100063) 경로: HTTP 401\n"
            "정류장 950건 조회(새 노선 0개), 실패 1개\n"
        )
        self.assertEqual(checks.count_failed_bus_lookups(log_text), 2)

    def test_find_skipped_overrides_returns_targets(self):
        log_text = "적용 1\n건너뜀(OSM 에 대상 없음): way 12\n건너뜀(OSM 에 대상 없음): node 3\n"
        self.assertEqual(checks.find_skipped_overrides(log_text), ["way 12", "node 3"])

    def test_find_comparison_date_skips_today_and_holidays(self):
        wednesday = date(2026, 12, 23)
        self.assertEqual(checks.find_comparison_date(wednesday, set()), date(2026, 12, 30))
        self.assertEqual(checks.find_comparison_date(wednesday, {"20261230"}), date(2027, 1, 6))


if __name__ == "__main__":
    unittest.main()
