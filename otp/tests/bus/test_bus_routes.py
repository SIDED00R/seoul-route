"""bus_routes 검증. 도중에 실패해도 이전 파일이 그대로 남는지 본다. 실행: cd otp && python -m pytest"""

from collections.abc import Iterator
from pathlib import Path

import pytest
from bus.bus_routes import BusRoute, BusStop, write_routes

_ROUTE = BusRoute(
    "1", "98", "8", False, "05:00", "23:00", 10, [BusStop("1", "가", "37.1", "127.1", 0)], [("37.1", "127.1")]
)


def _fail_after_first_route() -> Iterator[BusRoute]:
    yield _ROUTE
    raise ValueError("길 모양의 정류장이 정류장 순서와 다르다")


def test_write_routes_complete_replaces_file(tmp_path: Path):
    path = tmp_path / "buses.jsonl"
    path.write_text("이전", encoding="utf-8")
    assert write_routes(str(path), [_ROUTE]) == 1
    assert path.read_text(encoding="utf-8").startswith('{"route":{"busRouteId":"1"')
    assert list(tmp_path.iterdir()) == [path]


@pytest.mark.parametrize(
    ("make_routes", "error"),
    [(_fail_after_first_route, ValueError), (list, SystemExit)],
    ids=["fails_midway", "no_routes"],
)
def test_write_routes_failure_keeps_previous_file_only(tmp_path: Path, make_routes, error):
    path = tmp_path / "buses.jsonl"
    path.write_text("이전", encoding="utf-8")
    with pytest.raises(error):
        write_routes(str(path), make_routes())
    assert path.read_text(encoding="utf-8") == "이전"
    assert list(tmp_path.iterdir()) == [path]
