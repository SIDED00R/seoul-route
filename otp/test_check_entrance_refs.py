"""check_entrance_refs 검증. 실행: cd otp && python -m unittest test_check_entrance_refs"""

import io
import json
import os
import tempfile
import unittest
import urllib.parse
import zipfile
from unittest import mock

import check_entrance_refs

# 합성 좌표. 위도 0.0001도 ≈ 11m.
OURS = {"1": [(37.5000, 127.0)], "2": [(37.5010, 127.0)], "3": [(37.5020, 127.0)]}


class CompareTest(unittest.TestCase):
    def test_compare_all_within_match_distance_returns_no_issues(self):
        theirs = {"1": (37.50002, 127.0), "2": (37.50103, 127.0), "3": (37.5020, 127.0)}  # 2m·3m·0m
        self.assertEqual(check_entrance_refs.compare(OURS, theirs), [])

    def test_compare_kakao_number_at_our_other_exit_reports_renumbering(self):
        # 카카오 4번이 우리 3번 자리(새 출구가 생겨 번호가 밀린 경우)
        theirs = {"1": (37.5000, 127.0), "2": (37.5010, 127.0), "4": (37.50201, 127.0)}
        self.assertEqual(check_entrance_refs.compare(OURS, theirs), ["카카오 4번 자리가 우리 3번"])

    def test_compare_same_number_beyond_match_distance_reports_moved(self):
        theirs = {"1": (37.5000, 127.0), "2": (37.5016, 127.0), "3": (37.5020, 127.0)}
        self.assertEqual(
            check_entrance_refs.compare(OURS, theirs), ["2번 위치가 67m 다름", "카카오에 없는 우리 출구 2"]
        )

    def test_compare_number_only_in_kakao_reports_missing(self):
        theirs = {"1": (37.5000, 127.0), "2": (37.5010, 127.0), "3": (37.5020, 127.0), "5": (37.5050, 127.0)}
        self.assertEqual(check_entrance_refs.compare(OURS, theirs), ["카카오 5번(37.505000,127.000000)이 우리에 없음"])

    def test_compare_exit_only_in_ours_reports_stale(self):
        theirs = {"1": (37.5000, 127.0), "2": (37.5010, 127.0)}
        self.assertEqual(check_entrance_refs.compare(OURS, theirs), ["카카오에 없는 우리 출구 3"])

    def test_compare_no_kakao_result_returns_no_issues(self):
        self.assertEqual(check_entrance_refs.compare(OURS, {}), [])

    def test_compare_several_entrances_with_same_number_uses_nearest(self):
        # 우리 2번이 두 곳(노선별 출입구 등) — 카카오 2번이 두 번째 곳과 같으면 맞다
        ours = {"1": [(37.5000, 127.0)], "2": [(37.5030, 127.0), (37.5010, 127.0)]}
        self.assertEqual(check_entrance_refs.compare(ours, {"1": (37.5000, 127.0), "2": (37.50101, 127.0)}), [])


class LoadStationsTest(unittest.TestCase):
    def test_load_stations_numbered_entrances_grouped_by_parent(self):
        path = os.path.join(tempfile.mkdtemp(), "g.zip")
        with zipfile.ZipFile(path, "w") as archive:
            archive.writestr(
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
        stations = check_entrance_refs.load_stations(path)
        self.assertEqual(list(stations), ["ST_가나"])  # 번호 출입구가 없는 역은 뺀다
        station = stations["ST_가나"]
        self.assertEqual((station.base, station.latitude, station.longitude), ("가나", 37.5, 127.0))
        self.assertEqual(station.exits, {"2": [(37.5001, 127.0), (37.5004, 127.0)], "5-1": [(37.5002, 127.0)]})


def make_kakao_document(
    name: str, latitude: float, longitude: float, category: str = "교통,수송 > 교통시설 > 지하철,전철 > 지하철출구"
) -> dict:
    return {"place_name": name, "y": str(latitude), "x": str(longitude), "category_name": category}


class KakaoExitsTest(unittest.TestCase):
    """우리 1·2번 출구가 있는 '가나' 역. 카카오 검색 응답은 질의마다 정해 두고 urlopen 을 가짜로 바꾼다."""

    STATION = check_entrance_refs.Station("가나", 37.5, 127.0, {"1": [(37.5, 127.0)], "2": [(37.501, 127.0)]})
    ANSWERS = {
        "가나역 1번출구": [
            make_kakao_document("가나역 4호선 1번출구", 37.5001, 127.0),
            make_kakao_document("가나역 1번출구 앞 카페", 37.5001, 127.0, "카페"),
        ],
        "가나역 2번출구": [
            make_kakao_document("가나역 2번출구 앞 카페", 37.501, 127.0, "음식점 > 카페")
        ],  # 상점에 밀려 출구가 없다
        # 1.1km 쪽은 다른 역, 가까운 쪽은 '번 출구'(띄어 씀) 이름
        "가나역 3번출구": [
            make_kakao_document("가나역 3번출구", 37.51, 127.0),
            make_kakao_document("가나역 3번 출구", 37.5003, 127.0),
        ],
        "가나역 4번출구": [
            make_kakao_document("가나역 4번출구", 37.5002, 127.0, "부동산 > 중개업소")
        ],  # 출구 분류가 아니다
        "가나역 4호선 2번출구": [make_kakao_document("가나역 4호선 2번출구", 37.5011, 127.0)],
    }

    def run_fetch_kakao_exits(self) -> tuple[dict[str, tuple[float, float]], list[str]]:
        queries = []

        def fake_urlopen(request, timeout):
            query = urllib.parse.parse_qs(urllib.parse.urlsplit(request.full_url).query)["query"][0]
            queries.append(query)
            return io.BytesIO(json.dumps({"documents": self.ANSWERS.get(query, [])}).encode())

        with (
            mock.patch.object(check_entrance_refs.urllib.request, "urlopen", fake_urlopen),
            mock.patch.object(check_entrance_refs.time, "sleep"),
        ):
            found = check_entrance_refs.fetch_kakao_exits("k", self.STATION)
        return found, queries

    def test_fetch_kakao_exits_mixed_results_keeps_nearby_subway_exits_only(self):
        found, _ = self.run_fetch_kakao_exits()
        self.assertEqual(found, {"1": (37.5001, 127.0), "2": (37.5011, 127.0), "3": (37.5003, 127.0)})

    def test_fetch_kakao_exits_missing_number_requeried_with_line_name(self):
        _, queries = self.run_fetch_kakao_exits()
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


if __name__ == "__main__":
    unittest.main()
