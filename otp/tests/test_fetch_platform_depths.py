"""fetch_platform_depths 검증. 두 기관의 깊이를 승강장 기준으로 맞춰 읽는지 본다. 실행: cd otp && python -m pytest"""

import pytest
from fetch_platform_depths import read_incheon_depths, read_seoul_depths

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


def test_read_incheon_depths_converts_rail_depth_and_skips_surface():
    text = "\n".join([_INCHEON_HEADER, "7,까치울,18,지하", "2,서구청,20.2,지하", "2,운연,7.8,지상"])
    assert read_incheon_depths(text) == {
        ("까치울", "7호선"): pytest.approx(16.9),
        ("서해구청", "인천2호선"): pytest.approx(19.1),
    }


def test_read_incheon_depths_changed_columns_fails():
    with pytest.raises(SystemExit):
        read_incheon_depths("호선,역명,심도,비고\n")
