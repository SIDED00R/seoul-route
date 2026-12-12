"""check_entrance_refs 검증. 실행: cd otp && python -m unittest test_check_entrance_refs"""

import contextlib
import io
import json
import os
import sys
import tempfile
import unittest
import urllib.error
import zipfile
from unittest import mock

import check_entrance_refs as c

# 합성 좌표. 위도 0.0001도 ≈ 11m.
OURS = {"1": [(37.5000, 127.0)], "2": [(37.5010, 127.0)], "3": [(37.5020, 127.0)]}


class CompareTest(unittest.TestCase):
    def test_same_spots_match(self):
        theirs = {"1": (37.50002, 127.0), "2": (37.50103, 127.0), "3": (37.5020, 127.0)}  # 2m·3m·0m
        self.assertEqual(c.compare(OURS, theirs), [])

    def test_renumbered_exit_is_reported_with_our_number(self):
        # 카카오 4번이 우리 3번 자리(새 출구가 생겨 번호가 밀린 경우)
        theirs = {"1": (37.5000, 127.0), "2": (37.5010, 127.0), "4": (37.50201, 127.0)}
        issues = c.compare(OURS, theirs)
        self.assertIn("카카오 4번 자리가 우리 3번", issues)

    def test_missing_and_moved_and_stale(self):
        theirs = {"1": (37.5000, 127.0), "2": (37.5016, 127.0), "5": (37.5050, 127.0)}
        issues = c.compare(OURS, theirs)
        self.assertIn("2번 위치가 67m 다름", issues)
        self.assertIn("카카오 5번(37.505000,127.000000)이 우리에 없음", issues)
        self.assertIn("카카오에 없는 우리 출구 2,3", issues)

    def test_no_kakao_result_reports_nothing(self):
        self.assertEqual(c.compare(OURS, {}), [])

    def test_same_number_with_several_entrances_uses_nearest(self):
        # 우리 2번이 두 곳(노선별 출입구 등) — 카카오 2번이 두 번째 곳과 같으면 맞다
        ours = {"1": [(37.5000, 127.0)], "2": [(37.5030, 127.0), (37.5010, 127.0)]}
        self.assertEqual(c.compare(ours, {"1": (37.5000, 127.0), "2": (37.50101, 127.0)}), [])


class LoadStationsTest(unittest.TestCase):
    def test_reads_numbered_entrances_per_parent(self):
        path = os.path.join(tempfile.mkdtemp(), "g.zip")
        with zipfile.ZipFile(path, "w") as z:
            z.writestr(
                "stops.txt",
                "﻿stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station\n"
                "ST_가나,가나,37.5,127.0,1,\n"
                "RS_1,가나(4호선),37.5,127.0,,ST_가나\n"
                "EN_ST_가나_1,가나 2번 출구,37.5001,127.0,2,ST_가나\n"
                "EN_ST_가나_2,가나 5-1번 출구,37.5002,127.0,2,ST_가나\n"
                "EN_ST_가나_3,가나 출입구,37.5003,127.0,2,ST_가나\n"
                "EN_ST_가나_4,가나 2번 출구,37.5004,127.0,2,ST_가나\n"
                "ST_다라,다라,37.6,127.0,1,\n",
            )
        stations = c.load_stations(path)
        self.assertEqual(list(stations), ["ST_가나"])  # 번호 출입구가 없는 역은 뺀다
        st = stations["ST_가나"]
        self.assertEqual((st.base, st.lat, st.lon), ("가나", 37.5, 127.0))
        self.assertEqual(st.exits, {"2": [(37.5001, 127.0), (37.5004, 127.0)], "5-1": [(37.5002, 127.0)]})

    def test_ref_key_orders_numbers_then_subnumbers(self):
        self.assertEqual(sorted(["10", "2", "5-1", "5"], key=c.ref_key), ["2", "5", "5-1", "10"])


class LoadKeyTest(unittest.TestCase):
    def test_strips_matching_quotes_only(self):
        for value, want in [("abc", "abc"), ('"abc"', "abc"), ("'abc'", "abc"), ('"abc', '"abc')]:
            path = os.path.join(tempfile.mkdtemp(), ".env")
            with open(path, "w", encoding="utf-8") as f:
                f.write(f"OTHER=1\nKAKAO_REST_API_KEY={value}\n")
            self.assertEqual(c.load_key(path), want, value)


class SearchRetryTest(unittest.TestCase):
    """네트워크 오류·타임아웃은 다시 시도하고, 인증 오류는 바로 실패한다(urlopen 을 가짜로)."""

    def run_search(self, failures: list[Exception]):
        self.calls = 0  # 예외로 끝나도 호출 수를 본다

        def fake_urlopen(req, timeout):
            self.calls += 1
            if self.calls <= len(failures):
                raise failures[self.calls - 1]
            return io.BytesIO(json.dumps({"documents": [{"place_name": "x"}]}).encode())

        with mock.patch.object(c.urllib.request, "urlopen", fake_urlopen), mock.patch.object(c.time, "sleep"):
            return c.search("k", "가나역 1번출구")

    def test_network_error_is_retried(self):
        result = self.run_search([urllib.error.URLError("getaddrinfo failed"), ConnectionResetError()])
        self.assertEqual((result, self.calls), ([{"place_name": "x"}], 3))

    def test_timeout_exhausts_retries_then_raises(self):
        with self.assertRaises(TimeoutError):
            self.run_search([TimeoutError()] * 3)
        self.assertEqual(self.calls, 3)

    def test_auth_error_is_not_retried(self):
        # HTTPError 는 URLError 의 하위라 네트워크 오류로 다시 시도되면 안 된다
        with self.assertRaises(urllib.error.HTTPError) as e:
            self.run_search([urllib.error.HTTPError("u", 401, "Unauthorized", {}, None)] * 3)
        self.assertEqual((e.exception.code, self.calls), (401, 1))

    def test_server_error_is_retried(self):
        self.run_search([urllib.error.HTTPError("u", 503, "Unavailable", {}, None)])
        self.assertEqual(self.calls, 2)


def doc(name: str, lat: float, lon: float, category: str = "교통,수송 > 교통시설 > 지하철,전철 > 지하철출구") -> dict:
    return {"place_name": name, "y": str(lat), "x": str(lon), "category_name": category}


class KakaoExitsTest(unittest.TestCase):
    def test_collects_exits_and_retries_missing_numbers_with_line_name(self):
        st = c.Station("가나", 37.5, 127.0, {"1": [(37.5, 127.0)], "2": [(37.501, 127.0)]})
        answers = {
            "가나역 1번출구": [
                doc("가나역 4호선 1번출구", 37.5001, 127.0),
                doc("가나역 1번출구 앞 카페", 37.5001, 127.0, "카페"),
            ],
            "가나역 2번출구": [
                doc("가나역 2번출구 앞 카페", 37.501, 127.0, "음식점 > 카페")
            ],  # 상점에 밀려 출구가 없다
            # 1.1km 쪽은 다른 역, 가까운 쪽은 '번 출구'(띄어 씀) 이름
            "가나역 3번출구": [doc("가나역 3번출구", 37.51, 127.0), doc("가나역 3번 출구", 37.5003, 127.0)],
            "가나역 4번출구": [doc("가나역 4번출구", 37.5002, 127.0, "부동산 > 중개업소")],  # 출구 분류가 아니다
            "가나역 4호선 2번출구": [doc("가나역 4호선 2번출구", 37.5011, 127.0)],
        }
        queries = []

        def fake_search(key, query):
            queries.append(query)
            return answers.get(query, [])

        with mock.patch.object(c, "search", fake_search), mock.patch.object(c.time, "sleep"):
            found = c.kakao_exits("k", st)
        self.assertEqual(found, {"1": (37.5001, 127.0), "2": (37.5011, 127.0), "3": (37.5003, 127.0)})
        # 1번부터 우리 최대 번호 + EXTRA_NUMBERS 까지, 그다음 못 찾은 번호만 노선 이름을 붙여 다시
        self.assertEqual(
            queries,
            [
                "가나역 1번출구",
                "가나역 2번출구",
                "가나역 3번출구",
                "가나역 4번출구",
                "가나역 4호선 2번출구",
                "가나역 4호선 4번출구",
            ],
        )


class MainAbortTest(unittest.TestCase):
    def test_lookup_failure_keeps_partial_report_and_fails(self):
        stations = {
            "A": c.Station("가나", 37.5, 127.0, {"1": [(37.5, 127.0)]}),
            "B": c.Station("다라", 37.6, 127.0, {"1": [(37.6, 127.0)]}),
            "C": c.Station("마바", 37.7, 127.0, {"1": [(37.7, 127.0)]}),
        }
        looked_up = []

        def fake_exits(key, st):
            looked_up.append(st.base)
            if st.base == "다라":
                raise urllib.error.URLError("timed out")
            return {"1": (37.5, 127.0), "2": (37.51, 127.0)}

        out = os.path.join(tempfile.mkdtemp(), "r.md")
        printed = io.StringIO()
        with (
            mock.patch.object(c, "load_key", return_value="k"),
            mock.patch.object(c, "load_stations", return_value=stations),
            mock.patch.object(c, "kakao_exits", fake_exits),
            mock.patch.object(sys, "argv", ["x", "--out", out]),
            contextlib.redirect_stdout(printed),
        ):
            code = c.main()
        self.assertEqual(code, 1)
        self.assertEqual(looked_up, ["가나", "다라"])  # 첫 실패에서 멈춘다(인증 오류로 나머지 역을 다 돌지 않게)
        with open(out, encoding="utf-8") as f:
            report = f.read()
        self.assertIn("중단: 다라 조회 실패", report)
        self.assertIn("- 가나: 카카오 2번(37.510000,127.000000)이 우리에 없음", report)
        # refresh-data.ps1 이 마지막 줄을 요약으로 남긴다
        self.assertTrue(printed.getvalue().strip().splitlines()[-1].startswith("중단: 다라 조회 실패"))


if __name__ == "__main__":
    unittest.main()
