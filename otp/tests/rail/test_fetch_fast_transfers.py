"""fetch_fast_transfers 검증. 종착역으로 적힌 방면이 직전 역으로 바뀌는지 본다. 실행: cd otp && python -m pytest"""

import pytest
from rail.fetch_fast_transfers import convert_rows

_HEADER = (
    "철도운영기관명,노선명,역명,종착역명,환승철도운영기관,환승선명,환승이후역명,환승기점역명,차량순서,차량출입문번호"
)
_LOOP = ["시청", "신촌", "합정", "신도림", "사당", "강남", "잠실", "성수", "왕십리", "시청"]
_STATIONS_BY_LINE = {
    "2호선": [_LOOP, _LOOP[::-1]],
    "4호선": [["서울", "이촌", "사당", "남태령"], ["남태령", "사당", "이촌", "서울"]],
    "9호선": [["개화", "마곡나루", "당산"], ["당산", "마곡나루", "개화"]],
    "신분당선": [["신사", "강남", "양재"], ["양재", "강남", "신사"]],
}


def _convert(*rows: str) -> list[tuple[str, ...]]:
    entries, _ = convert_rows([_HEADER, *rows], _STATIONS_BY_LINE)
    return [tuple(entry.values()) for entry in entries]


def test_convert_loop_line_uses_next_station_stated_with_terminal():
    # 사당에서 시청은 신도림 쪽이 더 가깝지만 원본은 강남 쪽으로 도는 열차를 시청 방면으로 적는다.
    entries = _convert(
        "서울교통공사,4호선,사당,서울역,서울교통공사,2호선,강남,시청,1,1",
        "서울교통공사,2호선,사당,시청,서울교통공사,4호선,남태령,남태령,5,3",
    )
    assert ("2호선", "사당", "신도림", "4호선", "남태령", "5-3") in entries


def test_convert_blank_terminal_takes_the_remaining_direction():
    entries = _convert(
        "서울교통공사,4호선,사당,서울역,서울교통공사,2호선,강남,,1,1",
        "서울교통공사,4호선,사당,,서울교통공사,2호선,강남,,10,4",
    )
    assert entries == [
        ("4호선", "사당", "남태령", "2호선", "강남", "1-1"),
        ("4호선", "사당", "이촌", "2호선", "강남", "10-4"),
    ]


def test_convert_former_terminal_treated_as_passing_station():
    entries = _convert("네오트랜스주식회사,신분당선,강남,강남,서울교통공사,2호선,잠실,,1,1")
    assert entries == [("신분당선", "강남", "양재", "2호선", "잠실", "1-1")]


def test_convert_direction_unknown_dropped():
    lines = [_HEADER, "서울교통공사,4호선,사당,,서울교통공사,2호선,강남,,1,1"]
    entries, dropped = convert_rows(lines, _STATIONS_BY_LINE)
    assert (entries, dropped) == ([], ["4호선 사당 종착역 없음"])


def test_convert_other_region_with_same_line_name_excluded():
    assert _convert("부산교통공사,2호선,사당,시청,부산교통공사,4호선,남태령,남태령,5,3") == []


def test_convert_changed_header_raises():
    lines = [_HEADER.replace("종착역명", "방면"), "서울교통공사,4호선,사당,,서울교통공사,2호선,강남,,1,1"]
    with pytest.raises(SystemExit, match="종착역명"):
        convert_rows(lines, {})
