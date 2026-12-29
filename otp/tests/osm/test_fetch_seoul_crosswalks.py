"""fetch_seoul_crosswalks 검증. 서울시 응답만 대역이다. 실행: cd otp && python -m pytest"""

import io
import json
import urllib.request

import pytest
from osm.fetch_seoul_crosswalks import fetch_crosswalks

_ROWS = [
    {"NODE_TYPE": "NODE", "NODE_WKT": "POINT(127.0 37.5)", "LNKG_WKT": ""},
    {"NODE_TYPE": "LINK", "LNKG_WKT": "LINESTRING(127.0 37.5,127.00005 37.5001,127.0001 37.5002)"},
]


@pytest.fixture
def output_path(tmp_path):
    path = tmp_path / "seoul-crosswalks.csv"
    path.write_text("이전", encoding="utf-8")
    return path


def _answer_with(monkeypatch: pytest.MonkeyPatch, total: int) -> None:
    """전체가 total 행이라면서 _ROWS 두 행만 주는 응답."""
    payload = json.dumps({"tbTraficCrsng": {"list_total_count": total, "row": _ROWS}}).encode()
    monkeypatch.setattr(urllib.request, "urlopen", lambda url, timeout: io.BytesIO(payload))


def test_fetch_crosswalks_all_rows_received_writes_line_ends(output_path, monkeypatch):
    _answer_with(monkeypatch, total=2)

    assert fetch_crosswalks("key", str(output_path)) == 0
    assert output_path.read_text(encoding="utf-8").splitlines() == [
        "start_lat,start_lon,end_lat,end_lon",
        "37.5,127.0,37.5002,127.0001",
    ]


def test_fetch_crosswalks_fewer_rows_than_total_keeps_previous_file(output_path, monkeypatch):
    _answer_with(monkeypatch, total=3)

    assert fetch_crosswalks("key", str(output_path)) == 1
    assert output_path.read_text(encoding="utf-8") == "이전"
