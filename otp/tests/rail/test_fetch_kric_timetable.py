"""fetch_kric_timetable 검증. 레일포털 응답만 대역이다. 실행: cd otp && python -m pytest"""

import io
import json
import time
import urllib.request
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

import pytest
from rail.fetch_kric_timetable import fetch_lines

_STATION = {"railOprIsttCd": "KR", "stinConsOrdr": "1", "routNm": "서해선", "stinCd": "1", "stinNm": "대곡"}
_TRAIN = {"trnNo": "1001", "arvTm": "", "dptTm": "053000", "orgStinCd": "1", "tmnStinCd": "9"}


def _open_kr_station_only(url: str, **_: object) -> io.BytesIO:
    """운영기관 KR 의 역 하나만 있고 SW 는 역이 없는 노선."""
    parts = urlsplit(url)
    query = parse_qs(parts.query)
    if parts.path.endswith("stationTimetable"):
        body = [_TRAIN]
    elif parts.path.endswith("subwayRouteInfo") or query["railOprIsttCd"] == ["KR"]:
        body = [_STATION]
    else:
        body = []
    return io.BytesIO(json.dumps({"header": {"resultCode": "00"}, "body": body}).encode())


@pytest.fixture
def paths(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> list[Path]:
    monkeypatch.setattr(urllib.request, "urlopen", _open_kr_station_only)
    monkeypatch.setattr(time, "sleep", lambda seconds: None)
    paths = [tmp_path / "kric-stations.csv", tmp_path / "kric-timetable.csv"]
    for path in paths:
        path.write_text("이전", encoding="utf-8")
    return paths


def test_fetch_lines_all_operators_with_rows_replaces_files(paths: list[Path]):
    assert fetch_lines("key", str(paths[0]), str(paths[1]), [("SH", "KR", "WS")]) == 0
    assert [path.read_text(encoding="utf-8").splitlines()[1] for path in paths] == [
        "SH,KR,WS,서해선,1,1,대곡,,",
        "SH,8,1001,1,,053000,1,9",
    ]


def test_fetch_lines_operator_without_rows_keeps_previous_files(paths: list[Path]):
    targets = [("SH", "KR", "WS"), ("SH", "SW", "WS")]
    assert fetch_lines("key", str(paths[0]), str(paths[1]), targets) == 1
    assert [path.read_text(encoding="utf-8") for path in paths] == ["이전", "이전"]
