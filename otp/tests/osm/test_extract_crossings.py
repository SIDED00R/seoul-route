"""extract_crossings 검증. 작은 OSM 과 서울시 CSV 를 임시 폴더에 만들어 돌린다. 실행: cd otp && python -m pytest"""

import csv

import osmium
import pytest
from osm.extract_crossings import merge_crossings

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
# 노드 번호마다 (경도, 위도). 22 의 경도만 0.000001도로 반올림하면 0.00001도 자리가 바뀐다.
_UNDERPASS_NODES = {21: (127.0200050, 37.5000050), 22: (127.0210098, 37.5010050), 23: (127.0220050, 37.5000050)}


# 간선도로 옆을 나란히 지나는 지하차도
_ROAD_TUNNEL_NODES = {31: (127.000, 37.50005), 32: (127.005, 37.50005)}
# layer 가 음수지만 횡단보도가 있는 지상 버스전용도로
_BUSWAY_NODES = {41: (127.030, {}), 42: (127.0302, {"highway": "crossing"}), 43: (127.0304, {})}


def _make_line_across_road(longitude: float) -> str:
    return f"{_LATITUDE - 0.0001},{longitude},{_LATITUDE + 0.0001},{longitude}\n"


def _make_line_along_road(longitude: float) -> str:
    return f"{_LATITUDE},{longitude - 0.0001},{_LATITUDE},{longitude + 0.0001}\n"


@pytest.fixture
def run_merge(tmp_path):
    """OSM 과 서울시 CSV, 시군구 CSV 를 만들어 합치고 crossings.csv 에서 kind 인 행을 돌려준다."""
    osm_path, seoul_path = tmp_path / "seoul.osm.pbf", tmp_path / "seoul-crosswalks.csv"
    local_path, output_path = tmp_path / "local-crosswalks.csv", tmp_path / "crossings.csv"

    def run(seoul_lines: list[str], kind: str = "crosswalk", local_lines: tuple[str, ...] = ()) -> list[dict[str, str]]:
        with osmium.SimpleWriter(str(osm_path)) as writer:
            for node_id, (longitude, tags) in {**_MAJOR_NODES, **_ALLEY_NODES, **_BUSWAY_NODES}.items():
                writer.add(osmium.osm.mutable.Node(id=node_id, location=(longitude, _LATITUDE), tags=tags))
            writer.add(osmium.osm.mutable.Way(id=1, nodes=list(_MAJOR_NODES), tags={"highway": "primary"}))
            writer.add(osmium.osm.mutable.Way(id=2, nodes=list(_ALLEY_NODES), tags={"highway": "residential"}))
            busway_tags = {"highway": "busway", "layer": "-1"}
            writer.add(osmium.osm.mutable.Way(id=7, nodes=list(_BUSWAY_NODES), tags=busway_tags))
            for node_id, location in {**_UNDERPASS_NODES, **_ROAD_TUNNEL_NODES}.items():
                writer.add(osmium.osm.mutable.Node(id=node_id, location=location))
            writer.add(osmium.osm.mutable.Way(id=3, nodes=[21, 22], tags={"highway": "footway", "layer": "-1"}))
            writer.add(osmium.osm.mutable.Way(id=4, nodes=[21, 23], tags={"highway": "footway", "tunnel": "yes"}))
            writer.add(osmium.osm.mutable.Way(id=5, nodes=[22, 23], tags={"highway": "footway"}))
            writer.add(osmium.osm.mutable.Way(id=6, nodes=[31, 32], tags={"highway": "service", "tunnel": "yes"}))
        with open(seoul_path, "w", newline="", encoding="utf-8") as f:
            f.write("start_lat,start_lon,end_lat,end_lon\n")
            f.writelines(seoul_lines)
        local_path.write_text("\n".join(["region,lat,lon,length_meters,signal", *local_lines]), encoding="utf-8")
        merge_crossings(str(osm_path), str(seoul_path), str(local_path), str(output_path))
        with open(output_path, newline="", encoding="utf-8") as f:
            return [row for row in csv.DictReader(f) if row["kind"] == kind]

    return run


def test_merge_crossings_osm_only_keeps_signalized_and_marked_crossings(run_merge):
    rows = run_merge([])

    assert [(row["start_lon"], row["signal"]) for row in rows] == [
        ("127.001000", "0"),
        ("127.003000", "1"),
        ("127.004000", "1"),
        ("127.012000", "0"),
    ]


def test_merge_crossings_osm_point_becomes_line_across_road(run_merge):
    row = run_merge([])[1]

    # 차로 수가 없는 primary 의 폭 24m 가 남북으로 놓인다.
    assert (float(row["end_lat"]) - float(row["start_lat"])) * 110574 == pytest.approx(24, abs=0.3)
    assert row["start_lon"] == row["end_lon"]


def test_merge_crossings_seoul_crosswalk_takes_signal_from_osm_tag_or_road_class(run_merge):
    rows = run_merge([_make_line_across_road(longitude) for longitude in (127.0005, 127.002, 127.0115)])

    seoul_rows = [(row["start_lon"], row["signal"]) for row in rows if row["source"] == "seoul"]
    assert seoul_rows == [("127.000500", "1"), ("127.002000", "0"), ("127.011500", "0")]
    assert "127.002000" not in [row["start_lon"] for row in rows if row["source"] == "osm"]


def test_merge_crossings_footway_below_road_written_with_every_polyline_coordinate(run_merge):
    rows = run_merge([], kind="underpass")

    ends = [(row["start_lat"], row["start_lon"], row["end_lat"], row["end_lon"]) for row in rows]
    assert ends == [
        ("37.50000", "127.02000", "37.50000", "127.02200"),
        ("37.50000", "127.02000", "37.50100", "127.02100"),
        ("37.50000", "127.02000", "37.50100", "127.02101"),
    ]


@pytest.mark.parametrize(
    ("local_line", "signal", "length_meters"),
    [("가,37.5,127.0015,20,0", "0", 20), ("가,37.50007,127.0015,12,", "1", 12), ("가,37.5,127.0015,0,1", "1", 8)],
    ids=["no_signal", "roadside_unknown_signal", "unknown_length"],
)
def test_merge_crossings_local_point_becomes_line_across_road(run_merge, local_line, signal, length_meters):
    row = next(row for row in run_merge([], local_lines=(local_line,)) if row["source"] == "local")

    south, north = sorted([float(row["start_lat"]), float(row["end_lat"])])
    assert (row["start_lon"], row["end_lon"], row["signal"]) == ("127.001500", "127.001500", signal)
    assert (north - south) * 110574 == pytest.approx(length_meters, abs=0.3)
    assert (north + south) / 2 == pytest.approx(_LATITUDE, abs=0.000002)


def test_merge_crossings_region_with_points_off_road_dropped(run_merge):
    off_road = ["나,37.5005,127.0015,20,1"] * 2
    rows = run_merge([], local_lines=("나,37.5,127.0015,20,1", *off_road, "다,37.5,127.0025,20,1"))

    assert [row["start_lon"] for row in rows if row["source"] == "local"] == ["127.002500"]


def test_merge_crossings_surface_roads_beside_crosswalks_written_in_short_pieces(run_merge):
    rows = run_merge([_make_line_across_road(127.0005)], kind="road")

    # 횡단보도는 127.0005, 127.001, 127.003, 127.004, 127.012 에 있다. 노드 사이 88m 는 반으로 자른다.
    longitudes = [127.0, 127.0005, 127.001, 127.0025, 127.003, 127.0035, 127.004, 127.0115]
    assert [(row["start_lat"], row["start_lon"]) for row in rows] == [("37.500000", f"{x:.6f}") for x in longitudes]


def test_merge_crossings_busway_with_crosswalk_below_layer_zero_written_as_surface_road(run_merge):
    rows = run_merge([_make_line_across_road(127.0302)], kind="road")

    assert {"127.030000", "127.030200"} <= {row["start_lon"] for row in rows}


def test_merge_crossings_seoul_crosswalk_at_right_angle_keeps_osm_crossing(run_merge):
    rows = run_merge([_make_line_along_road(127.004)])

    assert "127.004000" in [row["start_lon"] for row in rows if row["source"] == "osm"]
