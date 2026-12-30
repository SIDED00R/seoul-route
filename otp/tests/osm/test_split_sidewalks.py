"""split_sidewalks 검증. 작은 OSM 을 나눈 뒤 그 결과에서 가장 싼 도보 경로를 찾아 본다. 실행: cd otp && python -m pytest"""

import csv
import heapq
import itertools
import math
from collections import defaultdict

import osmium
import pytest
from osm.split_sidewalks import split_roads

_LATITUDE = 37.5
_ROAD = {"highway": "secondary"}
_ALLEY = {"highway": "residential"}
# 동서로 난 큰길(1-2-3, 노드 사이 약 88m)의 2 에서 북쪽(10)과 남쪽(11) 골목이, 3 에서 북쪽(12) 골목이 갈라진다.
_NODES = {
    1: (127.000, _LATITUDE),
    2: (127.001, _LATITUDE),
    3: (127.002, _LATITUDE),
    10: (127.001, _LATITUDE + 0.0005),
    11: (127.001, _LATITUDE - 0.0005),
    12: (127.002, _LATITUDE + 0.0005),
}
_WAYS = {1: ([1, 2, 3], _ROAD), 2: ([10, 2], _ALLEY), 3: ([2, 11], _ALLEY), 4: ([3, 12], _ALLEY)}
# 남쪽으로 약 22m 떨어진 반대 방향 차도(4-5-6). 남쪽 골목(13)은 이 차도의 5 에서 갈라진다.
_TWO_CARRIAGEWAY_NODES = {
    **_NODES,
    4: (127.000, _LATITUDE - 0.0002),
    5: (127.001, _LATITUDE - 0.0002),
    6: (127.002, _LATITUDE - 0.0002),
    13: (127.001, _LATITUDE - 0.0007),
}
_TWO_CARRIAGEWAY_WAYS = {
    1: ([3, 2, 1], {"highway": "primary", "oneway": "yes"}),
    2: ([10, 2], _ALLEY),
    3: ([4, 5, 6], {"highway": "primary", "oneway": "yes"}),
    4: ([5, 13], _ALLEY),
}
# 같은 두 차도를 달리는 방향과 거꾸로 그린 것
_BACKWARD_CARRIAGEWAY_WAYS = {
    **_TWO_CARRIAGEWAY_WAYS,
    1: ([1, 2, 3], {"highway": "primary", "oneway": "-1"}),
    3: ([6, 5, 4], {"highway": "primary", "oneway": "-1"}),
}


def _make_crosswalk(longitude: float, south: float = 0.0001) -> list[str]:
    """큰길을 남북으로 가로지르는 서울시 횡단보도 행."""
    return [_LATITUDE + 0.0001, longitude, _LATITUDE - south, longitude, 1, "seoul", "crosswalk"]


def _measure(start: tuple[float, float], end: tuple[float, float]) -> float:
    return math.hypot((start[0] - end[0]) * 88260, (start[1] - end[1]) * 110574)


@pytest.fixture
def split(tmp_path):
    """OSM 과 횡단보도로 큰길을 나누고 결과의 (노드 좌표, 길)을 돌려준다."""
    source_path, crossings_path = tmp_path / "seoul.osm.pbf", tmp_path / "crossings.csv"
    output_path = tmp_path / "seoul-walk.osm.pbf"

    def run(nodes: dict, ways: dict, crosswalks: list[list], node_tags: dict | None = None) -> tuple[dict, dict]:
        with osmium.SimpleWriter(str(source_path)) as writer:
            for node_id, location in nodes.items():
                tags = (node_tags or {}).get(node_id, {})
                writer.add(osmium.osm.mutable.Node(id=node_id, location=location, tags=tags))
            for way_id, (references, tags) in ways.items():
                writer.add(osmium.osm.mutable.Way(id=way_id, nodes=references, tags=tags))
        with open(crossings_path, "w", newline="", encoding="utf-8") as f:
            header = ["start_lat", "start_lon", "end_lat", "end_lon", "signal", "source", "kind"]
            csv.writer(f).writerows([header, *crosswalks])
        split_roads(str(source_path), str(crossings_path), str(output_path))
        points, result = {}, {}
        for item in osmium.FileProcessor(str(output_path)):
            if item.is_node():
                points[item.id] = (item.location.lon, item.location.lat)
            else:
                result[item.id] = ([node.ref for node in item.nodes], dict(item.tags))
        return points, result

    return run


def _find_crossings(network: tuple[dict, dict], start: int, end: int) -> dict[str, float]:
    """가장 싼 도보 경로에서 큰길을 건너는 이음선의 종류마다 걷는 길이(m). 횡단보도 없는 이음선은 길이의 9.5배로 친다."""
    points, ways = network
    edges = defaultdict(list)
    for nodes, tags in ways.values():
        if tags.get("foot") == "no":
            continue
        kind = "unmarked" if tags.get("foot") == "use_sidepath" else tags.get("footway", "")
        for first, second in itertools.pairwise(nodes):
            edges[first].append((second, kind))
            edges[second].append((first, kind))
    order = itertools.count()  # 비용이 같을 때 사전끼리 비교하지 않게 한다
    queue, done = [(0.0, next(order), start, {})], set()
    while queue:
        cost, _, node, crossed = heapq.heappop(queue)
        if node == end:
            return crossed
        if node in done:
            continue
        done.add(node)
        for other, kind in edges[node]:
            meters = _measure(points[node], points[other])
            total = {**crossed, kind: crossed.get(kind, 0.0) + meters} if kind else crossed
            other_cost = cost + meters * (9.5 if kind == "unmarked" else 1.0)
            heapq.heappush(queue, (other_cost, next(order), other, total))
    raise AssertionError(f"{start} 에서 {end} 로 가는 길이 없다")


@pytest.mark.parametrize("road_tags", [_ROAD, {**_ROAD, "bridge": "yes"}], ids=["ground", "bridge"])
def test_split_no_crosswalk_crosses_by_unmarked_link(split, road_tags):
    network = split(_NODES, {**_WAYS, 1: ([1, 2, 3], road_tags)}, [])
    assert _find_crossings(network, 10, 11) == {"unmarked": pytest.approx(14.0, abs=0.3)}


def test_split_junction_of_wide_and_narrow_roads_costs_as_wide(split):
    roads = {1: ([1, 2, 3], {"highway": "primary"}), 2: ([10, 2, 11], {"highway": "tertiary"})}
    _, ways = split(_NODES, roads, [])
    assert {tags["highway"] for _, tags in ways.values() if tags.get("foot") == "use_sidepath"} == {"primary"}


def test_split_narrow_road_costs_as_narrow(split):
    _, ways = split(_NODES, {**_WAYS, 1: ([1, 2, 3], {"highway": "tertiary"})}, [])
    assert {tags["highway"] for _, tags in ways.values() if tags.get("foot") == "use_sidepath"} == {"tertiary"}


def test_split_crosswalk_nearby_detours_to_crosswalk(split):
    network = split(_NODES, _WAYS, [_make_crosswalk(127.0014)])
    assert _find_crossings(network, 10, 11) == {"crossing": pytest.approx(14.0, abs=0.3)}


def test_split_osm_crossing_node_crosses_by_crosswalk(split):
    network = split(_NODES, _WAYS, [], node_tags={2: {"highway": "crossing"}})
    assert _find_crossings(network, 10, 11).keys() == {"crossing"}


def test_split_same_side_alleys_do_not_cross(split):
    assert _find_crossings(split(_NODES, _WAYS, []), 10, 12) == {}


def test_split_north_alley_joins_north_corner(split):
    points, ways = split(_NODES, _WAYS, [])
    corner_latitude = points[ways[2][0][-1]][1]
    assert (corner_latitude - _LATITUDE) * 110574 == pytest.approx(7.0, abs=0.2)


def test_split_two_way_road_north_sidewalk_runs_west(split):
    points, ways = split(_NODES, _WAYS, [])
    corner = ways[2][0][-1]
    sidewalks = [nodes for nodes, tags in ways.values() if "oneway:bicycle" in tags and corner in nodes]
    longitudes = [points[node][0] for node in sidewalks[0]]
    assert longitudes == sorted(longitudes, reverse=True)


def test_split_roundabout_without_oneway_left_sidewalk_runs_forward(split):
    points, ways = split(_NODES, {**_WAYS, 1: ([1, 2, 3], {**_ROAD, "junction": "roundabout"})}, [])
    corner = ways[2][0][-1]
    sidewalks = [nodes for nodes, tags in ways.values() if "oneway:bicycle" in tags and corner in nodes]
    longitudes = [points[node][0] for node in sidewalks[0]]
    assert longitudes == sorted(longitudes)


@pytest.mark.parametrize("bicycle", ["no", "dismount"])
def test_split_road_with_bicycle_ban_keeps_ban_on_sidewalks(split, bicycle):
    _, ways = split(_NODES, {**_WAYS, 1: ([1, 2, 3], {**_ROAD, "bicycle": bicycle})}, [])
    assert [tags["bicycle"] for _, tags in ways.values() if "oneway:bicycle" in tags] == [bicycle, bicycle]


def test_split_existing_output_is_replaced_not_overwritten_in_place(split, tmp_path):
    output_path, linked_path = tmp_path / "seoul-walk.osm.pbf", tmp_path / "linked"
    output_path.write_bytes(b"previous")
    linked_path.hardlink_to(output_path)
    split(_NODES, _WAYS, [])
    assert linked_path.read_bytes() == b"previous"


def test_split_crosswalk_over_two_carriageways_crosses_both(split):
    network = split(_TWO_CARRIAGEWAY_NODES, _TWO_CARRIAGEWAY_WAYS, [_make_crosswalk(127.0012, south=0.0003)])
    assert _find_crossings(network, 10, 13).keys() == {"crossing"}


@pytest.mark.parametrize(
    "ways", [_TWO_CARRIAGEWAY_WAYS, _BACKWARD_CARRIAGEWAY_WAYS], ids=["drawn_forward", "drawn_backward"]
)
def test_split_divided_road_only_median_sidewalks_cost_more(split, ways):
    points, result = split(_TWO_CARRIAGEWAY_NODES, ways, [])
    sidewalks = [(nodes, tags["highway"]) for nodes, tags in result.values() if "oneway:bicycle" in tags]
    is_between = [_LATITUDE - 0.0002 < points[nodes[1]][1] < _LATITUDE for nodes, _ in sidewalks]
    assert sorted(zip(is_between, (highway for _, highway in sidewalks), strict=True)) == [
        *[(False, "residential")] * 2,
        *[(True, "secondary")] * 2,
    ]


def test_split_divided_trunk_keeps_trunk_cost_on_both_sides(split):
    trunk = {"highway": "trunk", "oneway": "yes"}
    ways = {**_TWO_CARRIAGEWAY_WAYS, 1: ([3, 2, 1], trunk), 3: ([4, 5, 6], trunk)}
    _, result = split(_TWO_CARRIAGEWAY_NODES, ways, [])
    assert [tags["highway"] for _, tags in result.values() if tags.get("foot") == "yes"] == ["trunk"] * 4


def test_split_parallel_roads_in_same_direction_have_no_median(split):
    ways = {**_TWO_CARRIAGEWAY_WAYS, 3: ([6, 5, 4], {**_ROAD, "oneway": "yes"})}
    _, result = split(_TWO_CARRIAGEWAY_NODES, ways, [])
    assert {tags["highway"] for _, tags in result.values() if "oneway:bicycle" in tags} == {"residential"}


def test_split_crosswalk_under_bridge_is_not_on_bridge(split):
    network = split(_NODES, {**_WAYS, 1: ([1, 2, 3], {**_ROAD, "bridge": "yes"})}, [_make_crosswalk(127.0014)])
    assert _find_crossings(network, 10, 11).keys() == {"unmarked"}


def test_split_bridge_sidewalk_stays_on_bridge(split):
    points, ways = split(_NODES, {**_WAYS, 1: ([1, 2, 3], {**_ROAD, "bridge": "yes"})}, [])
    offsets = [_measure(points[node], _NODES[2]) for node in ways[2][0] if node != 10]
    assert offsets == [pytest.approx(0.5, abs=0.1)]


@pytest.mark.parametrize(("foot", "sidewalk_count"), [({}, 0), ({"foot": "yes"}, 2)], ids=["unknown", "walkable"])
def test_split_underpass_beside_surface_road_has_no_sidewalks(split, foot, sidewalk_count):
    # 지하차도 1-2 옆의 지상을 골목 1-20-2 가 지난다.
    ways = {1: ([1, 2], {**_ROAD, "tunnel": "yes", **foot}), 2: ([1, 20, 2], _ALLEY)}
    _, result = split({**_NODES, 20: (127.0005, _LATITUDE + 0.0002)}, ways, [])
    assert result[1][1]["foot"] == "no"
    assert len([tags for _, tags in result.values() if "oneway:bicycle" in tags]) == sidewalk_count


def test_split_plaza_on_road_keeps_shape(split):
    plaza = [2, 10, 12, 3, 2]
    _, ways = split(_NODES, {**_WAYS, 5: (plaza, {"highway": "pedestrian", "area": "yes"})}, [])
    assert ways[5][0] == plaza
