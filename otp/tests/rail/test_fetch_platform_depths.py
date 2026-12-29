"""fetch_platform_depths 검증. 두 기관의 깊이를 승강장 기준으로 맞춰 읽는지 본다. 실행: cd otp && python -m pytest"""

import pytest
from rail.fetch_platform_depths import list_entrance_depths, read_incheon_depths, read_seoul_depths, read_seoul_grounds

_SEOUL_HEADER = "연번,호선,역명,층수,형식,지반고,레일면고,선로기준정거장깊이,정거장깊이,비고"
_INCHEON_HEADER = "호선,역 명,심도및높이,비고"


def test_read_seoul_depths_takes_platform_depth_and_renames_by_line():
    text = "\n".join(
        [
            _SEOUL_HEADER,
            "1,2,신대방,고가,상대식,108.97,128.45,-19.48,-18.38,",
            '2,7,신대방,B3,상대식,130.24,111.03,19.21,18.11,"보라매, 신림 방면"',
        ]
    )
    assert read_seoul_depths(text) == {("신대방", "2호선"): -18.38, ("신대방삼거리", "7호선"): 18.11}


def test_read_seoul_depths_changed_columns_fails():
    with pytest.raises(SystemExit):
        read_seoul_depths("호선,역명,층수,형식,지반고,레일면고,선로기준정거장깊이,정거장깊이,비고\n")


def test_read_seoul_grounds_blank_ground_skipped():
    text = "\n".join(
        [
            _SEOUL_HEADER,
            "1,5,왕십리,B5,섬식,122.42,92.54,29.88,28.78,",
            "2,8,암사역사공원,B2,상대식,-,-,18.38,17.28,",
        ]
    )
    assert read_seoul_grounds(text) == {("왕십리", "5호선"): 122.42}


def test_list_entrance_depths_adds_depth_from_entrances_of_much_higher_ground():
    depths = {
        ("왕십리", "2호선"): 12.45,
        ("왕십리", "5호선"): 28.78,
        ("대림", "2호선"): -18.55,
        ("대림", "7호선"): 16.02,
        ("부평", "인천1호선"): 26.8,
    }
    grounds = {
        ("왕십리", "2호선"): 118.41,
        ("왕십리", "5호선"): 122.42,
        ("대림", "2호선"): 108.8,
        ("대림", "7호선"): 111.78,
    }
    assert list_entrance_depths(depths, grounds) == {
        ("왕십리", "2호선"): [12.45, pytest.approx(16.46)],
        ("왕십리", "5호선"): [28.78, pytest.approx(24.77)],
        ("대림", "2호선"): [-18.55],
        ("대림", "7호선"): [16.02],
        ("부평", "인천1호선"): [26.8],
    }


def test_read_incheon_depths_converts_rail_depth_and_skips_surface():
    text = "\n".join([_INCHEON_HEADER, "7,까치울,18,지하", "2,서구청,20.2,지하", "2,운연,7.8,지상"])
    assert read_incheon_depths(text) == {
        ("까치울", "7호선"): pytest.approx(16.9),
        ("서해구청", "인천2호선"): pytest.approx(19.1),
    }


def test_read_incheon_depths_changed_columns_fails():
    with pytest.raises(SystemExit):
        read_incheon_depths("호선,역명,심도,비고\n")
