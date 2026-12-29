"""subway_overrides 검증. 실행: cd otp && python -m pytest"""

from rail.subway_overrides import apply_platforms, apply_transfers

_GURO_RULES = [
    {"line": "1호선", "station": "구로", "previous": "신도림", "next": "가산", "terminal": "광명", "platform": "9"},
    {"line": "1호선", "station": "구로", "previous": "신도림", "next": "가산", "platform": "3"},
    {"line": "2호선", "station": "성수", "next": "뚝섬", "platform": "2"},
]
_DAERIM_RULE = {
    "line": "7호선",
    "station": "대림",
    "previous": "신풍",
    "transfer_line": "2호선",
    "from": ["2-1", "8-4"],
    "to": ["1-1"],
}


def _transfer(previous: str, next_station: str, door: str) -> dict[str, str]:
    return {
        "line": "7호선",
        "station": "대림",
        "previous": previous,
        "transfer_line": "2호선",
        "next": next_station,
        "door": door,
    }


def test_apply_platforms_matching_terminal_uses_terminal_rule_before_general_rule():
    stations = ["신도림", "구로", "가산", "광명"]
    assert apply_platforms(_GURO_RULES, "1호선", stations, ["", "", "2", ""], is_express=False) == ["", "9", "2", ""]


def test_apply_platforms_other_terminal_uses_general_rule():
    stations = ["신도림", "구로", "가산", "천안"]
    assert apply_platforms(_GURO_RULES, "1호선", stations, ["", "", "2", ""], is_express=False) == ["", "3", "2", ""]


def test_apply_platforms_opposite_direction_unchanged():
    stations = ["가산", "구로", "신도림"]
    assert apply_platforms(_GURO_RULES, "1호선", stations, ["2", "", "1"], is_express=False) == ["2", "", "1"]


def test_apply_platforms_first_station_without_previous_filled():
    assert apply_platforms(_GURO_RULES, "2호선", ["성수", "뚝섬"], ["", "1"], is_express=False) == ["2", "1"]


def test_apply_platforms_express_rule_skips_local_train():
    rules = [{"line": "공항철도", "station": "2터미널", "next": "1터미널", "express": True, "platform": "1"}]
    assert apply_platforms(rules, "공항철도", ["2터미널", "1터미널"], ["2", ""], is_express=True) == ["1", ""]
    assert apply_platforms(rules, "공항철도", ["2터미널", "1터미널"], ["2", ""], is_express=False) == ["2", ""]


def test_apply_transfers_replaces_doors_for_every_next_station():
    other = _transfer("남구로", "신도림", "8-4")
    entries = [_transfer("신풍", "신도림", "8-4"), other, _transfer("신풍", "구로디지털단지", "2-1")]
    assert apply_transfers([_DAERIM_RULE], entries) == (
        [other, _transfer("신풍", "신도림", "1-1"), _transfer("신풍", "구로디지털단지", "1-1")],
        [],
    )


def test_apply_transfers_changed_source_kept_and_reported():
    entries = [_transfer("신풍", "신도림", "1-1")]
    assert apply_transfers([_DAERIM_RULE], entries) == (
        entries,
        ["7호선 대림 신풍 2호선: 원본 ['1-1'], 규칙 ['2-1', '8-4']"],
    )
