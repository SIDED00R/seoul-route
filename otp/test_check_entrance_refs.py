"""check_entrance_refs 검증. 실행: cd otp && python -m unittest test_check_entrance_refs"""

import os
import tempfile
import unittest
import zipfile

import check_entrance_refs as c

# 합성 좌표. 위도 0.0001도 ≈ 11m.
OURS = {"1": (37.5000, 127.0), "2": (37.5010, 127.0), "3": (37.5020, 127.0)}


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


class LoadStationsTest(unittest.TestCase):
    def test_reads_numbered_entrances_per_parent(self):
        path = os.path.join(tempfile.mkdtemp(), "g.zip")
        with zipfile.ZipFile(path, "w") as z:
            z.writestr("stops.txt", "﻿stop_id,stop_name,stop_lat,stop_lon,location_type,parent_station\n"
                       "ST_가나,가나,37.5,127.0,1,\n"
                       "RS_1,가나(4호선),37.5,127.0,,ST_가나\n"
                       "EN_ST_가나_1,가나 2번 출구,37.5001,127.0,2,ST_가나\n"
                       "EN_ST_가나_2,가나 5-1번 출구,37.5002,127.0,2,ST_가나\n"
                       "EN_ST_가나_3,가나 출입구,37.5003,127.0,2,ST_가나\n"
                       "ST_다라,다라,37.6,127.0,1,\n")
        stations = c.load_stations(path)
        self.assertEqual(list(stations), ["ST_가나"])  # 번호 출입구가 없는 역은 뺀다
        st = stations["ST_가나"]
        self.assertEqual((st.base, st.lat, st.lon), ("가나", 37.5, 127.0))
        self.assertEqual(st.exits, {"2": (37.5001, 127.0), "5-1": (37.5002, 127.0)})

    def test_ref_key_orders_numbers_then_subnumbers(self):
        self.assertEqual(sorted(["10", "2", "5-1", "5"], key=c.ref_key), ["2", "5", "5-1", "10"])


if __name__ == "__main__":
    unittest.main()
