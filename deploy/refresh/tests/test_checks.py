"""checks 검증. 실행: cd deploy/refresh && python -m unittest discover tests"""

import tempfile
import unittest
from datetime import date
from pathlib import Path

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


class CountEntriesTest(unittest.TestCase):
    def count(self, name: str, content: str) -> int:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / name
            path.write_text(content, encoding="utf-8")
            return checks.count_entries(path)

    def test_count_entries_csv_counts_lines(self):
        self.assertEqual(self.count("a.csv", "머리\n가\n나\n"), 3)

    def test_count_entries_single_line_json_counts_items(self):
        self.assertEqual(self.count("a.json", '[{"a": 1}, {"a": 2}]'), 2)

    def test_count_entries_broken_json_is_zero(self):
        self.assertEqual(self.count("a.json", '[{"a": 1}, {"a"'), 0)


class AccuracyTest(unittest.TestCase):
    def test_parse_accuracy_real_summary_reads_numbers(self):
        summary = "OD 20쌍, 유효 20. 우리 쪽은 …\n- ODsay 1순위 수단열이 우리 상위 3개 안: 17/20 (85%)\n"
        self.assertEqual(checks.parse_accuracy(summary), checks.Accuracy(total=20, valid=20, matched=17))

    def test_check_routes_found_pair_without_route_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_routes_found(checks.parse_accuracy("OD 20쌍, 유효 19. 상위 3개 안: 19/19"))

    def test_parse_accuracy_missing_match_line_raises(self):
        with self.assertRaises(RefreshError):
            checks.parse_accuracy("OD 20쌍, 유효 20.")

    def test_has_odsay_errors_odsay_failure_true(self):
        self.assertTrue(checks.has_odsay_errors("| 가→나 | 오류:  odsay: HTTP 429 | | | | |\n"))

    def test_has_odsay_errors_our_failure_false(self):
        self.assertFalse(
            checks.has_odsay_errors("| 가→나 | 오류: ours: 시간 초과 | | | | |\nODsay 값은 a.json 재사용\n")
        )

    def test_check_accuracy_loss_at_limit_passes(self):
        checks.check_accuracy_loss(checks.Accuracy(20, 20, 13), checks.Accuracy(20, 20, 15))

    def test_check_accuracy_loss_beyond_limit_raises(self):
        with self.assertRaises(RefreshError):
            checks.check_accuracy_loss(checks.Accuracy(20, 20, 12), checks.Accuracy(20, 20, 15))


class FindNewMismatchesTest(unittest.TestCase):
    def test_find_new_mismatches_ignores_known_ones_with_other_measurements(self):
        previous = "# 대조\n\n- 가나: 2번 위치가 67m 다름 / 카카오 5번(37.505000,127.000000)이 우리에 없음\n"
        current = (
            "# 대조\n\n- 가나: 2번 위치가 71m 다름 / 카카오 5번(37.505100,127.000000)이 우리에 없음 / "
            "카카오 6번(37.506000,127.000000)이 우리에 없음\n- 다라: 카카오 4번 자리가 우리 3번\n"
        )
        self.assertEqual(
            checks.find_new_mismatches(previous, current),
            ["가나: 카카오 6번(37.506000,127.000000)이 우리에 없음", "다라: 카카오 4번 자리가 우리 3번"],
        )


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

    def test_find_outdated_transfer_overrides_returns_rules(self):
        log_text = "빠른 환승 733행\n  제외: 4호선 사당\n  건너뜀(원본이 바뀜): 7호선 대림 신풍 2호선: 원본 ['1-1']\n"
        self.assertEqual(checks.find_outdated_transfer_overrides(log_text), ["7호선 대림 신풍 2호선: 원본 ['1-1']"])

    def test_find_comparison_date_on_wednesday_returns_next_wednesday(self):
        self.assertEqual(checks.find_comparison_date(date(2026, 12, 23), set()), date(2026, 12, 30))

    def test_find_comparison_date_holiday_skipped(self):
        self.assertEqual(checks.find_comparison_date(date(2026, 12, 23), {"20261230"}), date(2027, 1, 6))


if __name__ == "__main__":
    unittest.main()
