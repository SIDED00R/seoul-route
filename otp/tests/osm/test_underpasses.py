"""underpasses 검증. 실행: cd otp && python -m pytest"""

from types import SimpleNamespace

import pytest
from osm.underpasses import find_bypassed_underpasses

_ROAD = {"highway": "secondary"}
# 동서로 난 큰길(1~6, 100m 간격)의 가운데가 지하차도(3-4)다. 갈림길 2 와 5 사이를 지상 도로(2-7-5)가 잇는다.
_POINTS = {1: (0, 0), 2: (100, 0), 3: (200, 0), 4: (300, 0), 5: (400, 0), 6: (500, 0), 7: (250, 30), 8: (250, 400)}
_WEST_RAMP, _UNDERPASS, _EAST_RAMP, _SURFACE = 12, 13, 14, 16
_ROADS = {11: [1, 2], _WEST_RAMP: [2, 3], _UNDERPASS: [3, 4], _EAST_RAMP: [4, 5], 15: [5, 6]}


def _find(surface_nodes: list[int], underpass_tags: dict[str, str]) -> set[int]:
    ways = {way_id: SimpleNamespace(tags=_ROAD, nodes=nodes) for way_id, nodes in _ROADS.items()}
    ways[_UNDERPASS].tags = {**_ROAD, **underpass_tags}
    ways[_SURFACE] = SimpleNamespace(tags=_ROAD, nodes=surface_nodes)
    return find_bypassed_underpasses(ways, set(ways), _POINTS)


@pytest.mark.parametrize("tags", [{"tunnel": "yes"}, {"layer": "-1"}], ids=["tunnel", "layer"])
def test_find_bypassed_underpasses_surface_road_closes_underpass_and_ramps(tags):
    assert _find([2, 7, 5], tags) == {_WEST_RAMP, _UNDERPASS, _EAST_RAMP}


def test_find_bypassed_underpasses_direct_surface_road_keeps_surface_road():
    assert _find([2, 5], {"tunnel": "yes"}) == {_WEST_RAMP, _UNDERPASS, _EAST_RAMP}


@pytest.mark.parametrize("surface_nodes", [[2, 7], [2, 8, 5]], ids=["dead_end", "too_far"])
def test_find_bypassed_underpasses_no_close_surface_road_keeps_underpass(surface_nodes):
    assert _find(surface_nodes, {"tunnel": "yes"}) == set()


@pytest.mark.parametrize(
    "tags", [{"foot": "yes"}, {"sidewalk": "both"}, {"sidewalk:left": "yes"}], ids=["foot", "sidewalk", "one_side"]
)
def test_find_bypassed_underpasses_tagged_walkable_keeps_underpass(tags):
    assert _find([2, 7, 5], {"tunnel": "yes", **tags}) == set()


def test_find_bypassed_underpasses_ground_road_keeps_road():
    assert _find([2, 7, 5], {"tunnel": "no"}) == set()
