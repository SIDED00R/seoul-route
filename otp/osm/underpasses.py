"""지상으로도 비슷한 거리를 갈 수 있는 큰길 지하차도와 터널을 찾는다. split_sidewalks.py 가 찾은 길을 걷지 못하게 한다.

OSM 의 지하차도에는 걷지 못한다는 표시가 거의 없다. 기준과 예외를 넣는 법은 docs/crossing-wait.md 에 있다.
"""

import heapq
import itertools
import math
from collections import defaultdict
from collections.abc import Collection, Iterator, Mapping
from typing import Protocol

from walk_audit.foot_graph import WALK, classify

_SIDEWALK_VALUES = {"yes", "both", "left", "right"}
_WALK_ALLOWED = {"yes", "designated", "permissive"}
# 지상으로 돌아가는 길이 이 배율이나 이만큼 더한 거리까지면 비슷한 거리로 본다.
_BYPASS_RATIO = 1.3
_BYPASS_EXTRA_METERS = 60.0
_RAMP_METERS = 500.0  # 지하차도 끝에서 첫 갈림길까지 진입로로 보는 거리
_MAXIMUM_ENDS = 6  # 안에서 갈라지는 지하차도의 끝이 이보다 많으면 판단하지 않는다
_CELL_METERS = 1000.0

_Point = tuple[float, float]  # 평면 좌표(동쪽 m, 북쪽 m)
_Edges = dict[int, dict[int, float]]  # 노드 → {이웃 노드: 거리 m}


class _Way(Protocol):
    tags: dict[str, str]
    nodes: list[int]


def find_bypassed_underpasses(
    ways: Mapping[int, _Way], roads: Collection[int], points: Mapping[int, _Point]
) -> set[int]:
    """걷지 못하게 할 지하차도, 터널, 그 진입로의 way id.

    Args:
        ways: way id 마다 태그와 노드.
        roads: ways 가운데 지금 걸을 수 있는 큰길의 id.
        points: 노드 id 마다 평면 좌표.
    """
    below = {way_id for way_id in roads if _is_below(ways[way_id].tags) and not _has_sidewalk(ways[way_id].tags)}
    surface = _connect(_list_walkable_near(ways, below, points), points)
    roads_by_node = defaultdict(set)
    for way_id in set(roads) - below:
        for node in ways[way_id].nodes:
            roads_by_node[node].add(way_id)
    closed = set()
    for group in _group_connected({way_id: ways[way_id].nodes for way_id in below}):
        ramps = _find_ramps(_connect([ways[way_id].nodes for way_id in group], points), surface)
        if ramps is None:
            continue
        closed |= group
        for nodes in ramps:
            beside = set(itertools.chain.from_iterable(roads_by_node[node] for node in nodes))
            closed |= {way_id for way_id in beside if set(nodes).issuperset(ways[way_id].nodes)}
    return closed


def _is_below(tags: dict[str, str]) -> bool:
    return tags.get("tunnel", "no") != "no" or tags.get("layer", "").startswith("-")


def _has_sidewalk(tags: dict[str, str]) -> bool:
    return tags.get("foot") in _WALK_ALLOWED or any(
        key.startswith("sidewalk") and value in _SIDEWALK_VALUES for key, value in tags.items()
    )


def _to_cell(point: _Point) -> tuple[int, int]:
    return int(point[0] // _CELL_METERS), int(point[1] // _CELL_METERS)


def _list_walkable_near(ways: Mapping[int, _Way], below: set[int], points: Mapping[int, _Point]) -> Iterator[list[int]]:
    """지하차도 둘레 칸을 지나는 걷는 길의 노드들. below 는 뺀다."""
    centers = {_to_cell(points[node]) for way_id in below for node in ways[way_id].nodes}
    steps = list(itertools.product((-1, 0, 1), repeat=2))
    cells = {(column + i, row + j) for column, row in centers for i, j in steps}
    for way_id, way in ways.items():
        if way_id in below or classify(way.tags) != WALK or way.tags.get("motorroad") == "yes":
            continue
        if any(_to_cell(points[node]) in cells for node in way.nodes):
            yield way.nodes


def _connect(lines: Iterator[list[int]] | list[list[int]], points: Mapping[int, _Point]) -> _Edges:
    edges: _Edges = defaultdict(dict)
    for nodes in lines:
        for start, end in itertools.pairwise(nodes):
            edges[start][end] = edges[end][start] = math.dist(points[start], points[end])
    return edges


def _group_connected(nodes_by_way: dict[int, list[int]]) -> list[set[int]]:
    """노드를 나눠 쓰는 way 끼리 묶는다."""
    ways_by_node = defaultdict(set)
    for way_id, nodes in nodes_by_way.items():
        for node in nodes:
            ways_by_node[node].add(way_id)
    groups, remaining = [], set(nodes_by_way)
    while remaining:
        group, pending = set(), [remaining.pop()]
        while pending:
            way_id = pending.pop()
            group.add(way_id)
            linked = set(itertools.chain.from_iterable(ways_by_node[node] for node in nodes_by_way[way_id])) & remaining
            remaining -= linked
            pending += linked
        groups.append(group)
    return groups


def _find_ramps(below: _Edges, surface: _Edges) -> list[list[int]] | None:
    """지하차도 한 줄기의 모든 끝 사이를 지상으로 비슷한 거리에 갈 수 있으면 끝마다 진입로 노드들을, 아니면 None."""
    ends = [node for node, neighbors in below.items() if len(neighbors) == 1 or node in surface]
    if not 2 <= len(ends) <= _MAXIMUM_ENDS:
        return None
    ramps = {end: _trace_ramp(end, surface) for end in ends}
    for start, end in itertools.combinations(ends, 2):
        (start_nodes, start_meters), (end_nodes, end_meters) = ramps[start], ramps[end]
        through_meters = start_meters + _measure_shortest(below, start, end, math.inf) + end_meters
        limit_meters = max(through_meters * _BYPASS_RATIO, through_meters + _BYPASS_EXTRA_METERS)
        if _measure_shortest(surface, start_nodes[-1], end_nodes[-1], limit_meters) > limit_meters:
            return None
    return [nodes for nodes, _ in ramps.values()]


def _trace_ramp(end: int, surface: _Edges) -> tuple[list[int], float]:
    """지하차도 끝에서 첫 갈림길까지의 노드와 거리. _RAMP_METERS 안에 갈림길이 없으면 끝 노드만."""
    nodes, meters = [end], 0.0
    while meters <= _RAMP_METERS:
        onward = [node for node in surface.get(nodes[-1], ()) if node not in nodes]
        if len(onward) != 1:
            return nodes, meters
        meters += surface[nodes[-1]][onward[0]]
        nodes.append(onward[0])
    return [end], 0.0


def _measure_shortest(edges: _Edges, start: int, end: int, limit_meters: float) -> float:
    """start 에서 end 까지 최단 거리(m). limit_meters 안에 닿지 못하면 무한대."""
    best = {start: 0.0}
    queue = [(0.0, start)]
    while queue:
        meters, node = heapq.heappop(queue)
        if node == end:
            return meters
        if meters > best[node]:
            continue
        for neighbor, step_meters in edges.get(node, {}).items():
            total_meters = meters + step_meters
            if total_meters <= limit_meters and total_meters < best.get(neighbor, math.inf):
                best[neighbor] = total_meters
                heapq.heappush(queue, (total_meters, neighbor))
    return math.inf
