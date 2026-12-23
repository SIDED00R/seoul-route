"""fetch_seoul_crosswalks 검증. 서울시 응답만 대역이다. 실행: cd otp && python -m pytest"""

import sys

import fetch_seoul_crosswalks
import pytest

_ROWS = [
    {"NODE_TYPE": "NODE", "NODE_WKT": "POINT(127.0 37.5)", "LNKG_WKT": ""},
    {"NODE_TYPE": "LINK", "LNKG_WKT": "LINESTRING(127.0 37.5,127.00005 37.5001,127.0001 37.5002)"},
]


@pytest.fixture
def output_path(tmp_path, monkeypatch):
    path = tmp_path / "seoul-crosswalks.csv"
    path.write_text("이전", encoding="utf-8")
    monkeypatch.setattr(fetch_seoul_crosswalks, "_OUTPUT_PATH", str(path))
    monkeypatch.setattr(fetch_seoul_crosswalks, "_read_api_key", lambda: "key")
    monkeypatch.setattr(sys, "argv", ["fetch_seoul_crosswalks.py"])
    return path


def test_main_all_rows_received_writes_line_ends(output_path, monkeypatch):
    page = {"list_total_count": 2, "row": _ROWS}
    monkeypatch.setattr(fetch_seoul_crosswalks, "_fetch_page", lambda key, first: page)

    assert fetch_seoul_crosswalks.main() == 0
    assert output_path.read_text(encoding="utf-8").splitlines() == [
        "start_lat,start_lon,end_lat,end_lon",
        "37.5,127.0,37.5002,127.0001",
    ]


def test_main_fewer_rows_than_total_keeps_previous_file(output_path, monkeypatch):
    page = {"list_total_count": 3, "row": _ROWS}
    monkeypatch.setattr(fetch_seoul_crosswalks, "_fetch_page", lambda key, first: page)

    assert fetch_seoul_crosswalks.main() == 1
    assert output_path.read_text(encoding="utf-8") == "이전"
