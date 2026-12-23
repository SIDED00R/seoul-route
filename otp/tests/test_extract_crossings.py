"""extract_crossings 검증. 작은 OSM 과 서울시 CSV 를 임시 폴더에 만들어 돌린다. 실행: cd otp && python -m pytest"""

import csv
import sys

import extract_crossings
import osmium
import pytest

_LATITUDE = 37.5
# 노드 번호마다 (경도, 태그). 서로 약 88m 떨어져 있고, 1~6 은 간선도로, 11~13 은 골목 위에 있다.
_MAJOR_NODES = {
    1: (127.000, {}),
    2: (127.001, {"highway": "crossing", "crossing": "uncontrolled"}),
    3: (127.002, {"highway": "crossing", "crossing:signals": "no"}),
    4: (127.003, {"highway": "crossing", "crossing": "traffic_signals"}),
    5: (127.004, {"highway": "crossing"}),
    6: (127.005, {"highway": "crossing", "crossing": "unmarked"}),
}
_ALLEY_NODES = {
    11: (127.010, {}),
    12: (127.011, {"highway": "crossing"}),
    13: (127.012, {"highway": "crossing", "crossing": "zebra"}),
}


def _make_line_across_road(longitude: float) -> str:
    return f"{_LATITUDE - 0.0001},{longitude},{_LATITUDE + 0.0001},{longitude}\n"


def _make_line_along_road(longitude: float) -> str:
    return f"{_LATITUDE},{longitude - 0.0001},{_LATITUDE},{longitude + 0.0001}\n"


@pytest.fixture
def run_extract(tmp_path, monkeypatch):
    """OSM 과 서울시 CSV 를 만들고 main 을 돌려 crossings.csv 의 행을 돌려준다."""

    def run(seoul_lines: list[str]) -> list[dict[str, str]]:
        with osmium.SimpleWriter(str(tmp_path / "seoul.osm.pbf")) as writer:
            for node_id, (longitude, tags) in {**_MAJOR_NODES, **_ALLEY_NODES}.items():
                writer.add(osmium.osm.mutable.Node(id=node_id, location=(longitude, _LATITUDE), tags=tags))
            writer.add(osmium.osm.mutable.Way(id=1, nodes=list(_MAJOR_NODES), tags={"highway": "primary"}))
            writer.add(osmium.osm.mutable.Way(id=2, nodes=list(_ALLEY_NODES), tags={"highway": "residential"}))
        with open(tmp_path / "seoul-crosswalks.csv", "w", newline="", encoding="utf-8") as f:
            f.write("start_lat,start_lon,end_lat,end_lon\n")
            f.writelines(seoul_lines)
        monkeypatch.setattr(extract_crossings, "_OSM_PATH", str(tmp_path / "seoul.osm.pbf"))
        monkeypatch.setattr(extract_crossings, "_SEOUL_PATH", str(tmp_path / "seoul-crosswalks.csv"))
        monkeypatch.setattr(extract_crossings, "_OUTPUT_PATH", str(tmp_path / "crossings.csv"))
        monkeypatch.setattr(sys, "argv", ["extract_crossings.py"])
        assert extract_crossings.main() == 0
        with open(tmp_path / "crossings.csv", newline="", encoding="utf-8") as f:
            return list(csv.DictReader(f))

    return run


def test_main_osm_only_keeps_signalized_and_marked_crossings(run_extract):
    rows = run_extract([])

    assert [(row["start_lon"], row["signal"]) for row in rows] == [
        ("127.001000", "0"),
        ("127.003000", "1"),
        ("127.004000", "1"),
        ("127.012000", "0"),
    ]


def test_main_osm_point_becomes_line_across_road(run_extract):
    row = run_extract([])[1]

    # 차로 수가 없는 primary 의 폭 24m 가 남북으로 놓인다.
    assert (float(row["end_lat"]) - float(row["start_lat"])) * 110574 == pytest.approx(24, abs=0.3)
    assert row["start_lon"] == row["end_lon"]


def test_main_seoul_crosswalk_takes_signal_from_osm_tag_or_road_class(run_extract):
    rows = run_extract([_make_line_across_road(longitude) for longitude in (127.0005, 127.002, 127.0115)])

    seoul_rows = [(row["start_lon"], row["signal"]) for row in rows if row["source"] == "seoul"]
    assert seoul_rows == [("127.000500", "1"), ("127.002000", "0"), ("127.011500", "0")]
    assert "127.002000" not in [row["start_lon"] for row in rows if row["source"] == "osm"]


def test_main_seoul_crosswalk_at_right_angle_keeps_osm_crossing(run_extract):
    rows = run_extract([_make_line_along_road(127.004)])

    assert "127.004000" in [row["start_lon"] for row in rows if row["source"] == "osm"]
