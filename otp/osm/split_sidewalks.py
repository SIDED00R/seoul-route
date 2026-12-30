"""큰길을 양쪽 보행선으로 나눈 그래프 빌드용 OSM(seoul-walk.osm.pbf)을 만든다. extract_crossings.py 뒤에 돌린다.

OSM 도로는 선 하나라, 그대로 쓰면 도보 경로가 골목이 만나는 곳마다 큰길을 건넌다. 큰길을 이음선으로 건너게 하고,
횡단보도가 없는 이음선에는 비용을 더한다. 자세한 기준은 docs/crossing-wait.md 에 있다.
"""

import argparse
import csv
import itertools
import math
import os
import sys
from collections import defaultdict
from dataclasses import dataclass

import osmium

from osm.underpasses import find_bypassed_underpasses

_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_SOURCE_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
_CROSSINGS_PATH = os.path.join(_DATA_DIRECTORY, "crossings.csv")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "seoul-walk.osm.pbf")
_ROADS = {"trunk", "trunk_link", "primary", "primary_link", "secondary", "secondary_link", "tertiary", "tertiary_link"}
# 큰길을 나눌 서울 둘레의 사각형. 횡단보도 자료가 적은 곳까지 나누면 먼 횡단보도로 돌아가는 길을 고른다.
_MIN_LONGITUDE, _MIN_LATITUDE, _MAX_LONGITUDE, _MAX_LATITUDE = 126.70, 37.38, 127.25, 37.75
_FOOTPATHS = {"footway", "path", "pedestrian", "cycleway", "steps", "corridor", "platform"}
_PLATFORM_KEYS = ("public_transport", "railway")
# 보행선은 골목과 보행 비용이 같은 태그로 둔다. footway 로 두면 골목보다 싸서 더 긴 큰길로 돌아간다.
_SIDEWALK = {"highway": "residential", "motor_vehicle": "no", "foot": "yes", "bicycle": "yes", "oneway:bicycle": "yes"}
# 방향별로 나뉜 도로의 중앙분리대 쪽 보행선은 보행 비용이 비싼 등급으로 둔다. 중앙버스정류장이 붙는 선이라 없애지 않는다.
_MEDIAN_HIGHWAY = "secondary"
_CROSSWALK = {"highway": "footway", "footway": "crossing", "bicycle": "yes"}
# 횡단보도가 없는 이음선. 건너는 도로의 등급을 highway 로 더하면 OTP 기본 태그 매퍼에서 걷는 시간은 그대로이고 보행 안전
# 비용만 거리의 6.25배(tertiary), 9.5배(secondary), 13배(primary)가 된다. 횡단보도 자료가 빠진 곳이 있어 막지 않는다.
_UNMARKED = {"foot": "use_sidepath", "motor_vehicle": "no"}
_UNMARKED_KINDS = ("tertiary", "secondary", "primary")  # 비용이 낮은 순서. trunk 는 사실상 막히므로 primary 로 본다
_SIDEWALK_METERS = 7.0  # 도로 가운데선에서 보행선까지
# 다리·굴의 보행선은 거의 벌리지 않는다. 벌리면 아래 도로의 출입구와 정류장이 다리 위 보행선에 붙는다.
_ELEVATED_METERS = 0.5
_CROSSWALK_MARGIN_METERS = 3.0  # 횡단보도 선이 도로 가운데선에 못 미친 경우를 위해 양 끝을 늘리는 길이
_SAME_NODE_METERS = 2.5
_MINIMUM_CROSSING_SINE = 0.35  # 도로와 약 20도 안쪽으로 나란한 횡단보도 선은 그 도로를 건너지 않는다
_MEDIAN_REACH_METERS = 40.0  # 반대 방향 차도를 찾는 거리
_MINIMUM_OPPOSITE_SINE = 0.8  # 왼쪽 수직선과 이보다 비스듬한 차도는 마주 달리는 차도가 아니다
_FIRST_ID = 910_000_000_000  # patch_osm.py 가 만드는 id(900_000_000_000 이상)와 겹치지 않는 대역
_CELL_METERS = 50.0
_FULL_TURN = 2 * math.pi
_METERS_PER_LATITUDE = 110574.0
_METERS_PER_LONGITUDE = 111320.0 * math.cos(math.radians(37.55))

_Point = tuple[float, float]  # 서울 근처 평면 좌표(동쪽 m, 북쪽 m)


@dataclass
class _Way:
    tags: dict[str, str]
    nodes: list[int]


class _Network:
    """OSM 의 길과 노드. 지상으로 갈 수 있는 지하차도(underpasses)는 걷지 못하게 한다.

    roads 는 나눌 큰길이고, 새로 만든 노드와 길은 new_points 와 new_ways 에 모은다.
    """

    def __init__(self, source_path: str):
        self.points: dict[int, _Point] = {}
        self.crosswalk_nodes: set[int] = set()
        self.ways: dict[int, _Way] = {}
        self.new_points: dict[int, _Point] = {}
        self.new_ways: list[_Way] = []
        for item in osmium.FileProcessor(source_path, osmium.osm.NODE | osmium.osm.WAY):
            if item.is_node():
                self.points[item.id] = _to_plane(item.location.lat, item.location.lon)
                if item.tags.get("highway") == "crossing":
                    self.crosswalk_nodes.add(item.id)
            elif "highway" in item.tags or "platform" in [item.tags.get(key) for key in _PLATFORM_KEYS]:
                nodes = [reference for reference, _ in itertools.groupby(node.ref for node in item.nodes)]
                self.ways[item.id] = _Way(dict(item.tags), nodes)
        roads = {way_id for way_id, way in self.ways.items() if _is_walkable_road(way.tags)}
        self.underpasses = find_bypassed_underpasses(self.ways, roads, self.points)
        for way_id in self.underpasses:
            self.ways[way_id].tags["foot"] = "no"
        self.roads = {
            way_id: self.ways[way_id]
            for way_id in sorted(roads - self.underpasses)
            if any(_is_near_seoul(self.points[node]) for node in self.ways[way_id].nodes)
        }

    def add_node(self, point: _Point) -> int:
        node = _FIRST_ID + len(self.new_points)
        self.points[node] = self.new_points[node] = point
        return node

    def measure_angle(self, start: int, end: int) -> float:
        (x1, y1), (x2, y2) = self.points[start], self.points[end]
        return math.atan2(y2 - y1, x2 - x1)

    def move(self, node: int, angle: float, meters: float) -> _Point:
        x, y = self.points[node]
        return x + math.cos(angle) * meters, y + math.sin(angle) * meters


def _to_plane(latitude: float, longitude: float) -> _Point:
    return longitude * _METERS_PER_LONGITUDE, latitude * _METERS_PER_LATITUDE


def _is_near_seoul(point: _Point) -> bool:
    (west, south), (east, north) = _to_plane(_MIN_LATITUDE, _MIN_LONGITUDE), _to_plane(_MAX_LATITUDE, _MAX_LONGITUDE)
    return west <= point[0] <= east and south <= point[1] <= north


def _is_walkable_road(tags: dict[str, str]) -> bool:
    foot, access = tags.get("foot"), tags.get("access")
    is_walkable = foot != "no" and (bool(foot) or access not in ("no", "private")) and tags.get("motorroad") != "yes"
    return tags.get("highway") in _ROADS and is_walkable and tags.get("area") != "yes"


def _is_elevated(tags: dict[str, str]) -> bool:
    return any(tags.get(key, "no") not in ("no", "0") for key in ("bridge", "tunnel", "layer"))


def _get_oneway(tags: dict[str, str]) -> str | None:
    return tags.get("oneway", "yes" if tags.get("junction") == "roundabout" else None)


def _intersect(start: _Point, unit: _Point, first: _Point, second: _Point) -> tuple[float, float, float]:
    """start 에서 unit 방향으로 뻗은 직선이 선분 first-second 를 지나는 (사잇각의 사인, 직선을 따라 m, 선분 위 비율).

    사인은 선분이 직선의 왼쪽을 향하면 양수다. 나란하면 모두 0 이다."""
    segment_x, segment_y = second[0] - first[0], second[1] - first[1]
    cross = unit[0] * segment_y - unit[1] * segment_x
    if not cross:
        return 0.0, 0.0, 0.0
    offset_x, offset_y = first[0] - start[0], first[1] - start[1]
    along = (offset_x * segment_y - offset_y * segment_x) / cross
    fraction = (offset_x * unit[1] - offset_y * unit[0]) / cross
    return cross / math.hypot(segment_x, segment_y), along, fraction


def _list_cells(start: _Point, end: _Point) -> itertools.product:
    columns, rows = (
        range(int(min(values) // _CELL_METERS), int(max(values) // _CELL_METERS) + 1)
        for values in zip(start, end, strict=True)
    )
    return itertools.product(columns, rows)


class _CrosswalkInserter:
    """서울시와 시군구의 횡단보도 선이 큰길을 가로지르는 곳에 횡단보도 노드를 넣는다."""

    def __init__(self, network: _Network):
        self._network = network
        self._segments = defaultdict(set)  # 칸 → (길 id, 선분 번호)
        self._inserted = defaultdict(list)  # (길 id, 선분 번호) → (선분 시작에서 m, 노드)
        for way_id, way in network.roads.items():
            if _is_elevated(way.tags):
                continue
            for i, (start, end) in enumerate(itertools.pairwise(way.nodes)):
                for cell in _list_cells(network.points[start], network.points[end]):
                    self._segments[cell].add((way_id, i))

    def insert(self, crossings_path: str) -> list[list[int]]:
        """횡단보도마다 지나는 차도의 노드를 순서대로 묶어 돌려준다. 방향별로 나뉜 도로는 한 횡단보도가 차도를 둘 지난다."""
        chains = []
        with open(crossings_path, newline="", encoding="utf-8") as f:
            for row in csv.DictReader(f):
                # OSM 에서 온 횡단보도는 이미 highway=crossing 노드다.
                if row["kind"] == "crosswalk" and row["source"] != "osm":
                    start = _to_plane(float(row["start_lat"]), float(row["start_lon"]))
                    end = _to_plane(float(row["end_lat"]), float(row["end_lon"]))
                    chains.append([self._mark(*hit) for _, *hit in self._find_roads(start, end)])
        for way_id, way in self._network.roads.items():
            nodes = []
            for i, node in enumerate(way.nodes):
                nodes += [node, *(inserted for _, inserted in sorted(self._inserted.get((way_id, i), [])))]
            way.nodes = nodes
        self._network.crosswalk_nodes.update(itertools.chain.from_iterable(chains))
        return chains

    def _find_roads(self, start: _Point, end: _Point) -> list[tuple[float, int, int, float, float]]:
        """선이 가로지르는 큰길 선분을 (선을 따라 m, 길 id, 선분 번호, 선분 시작에서 m, 선분 길이) 순서로 돌려준다."""
        length = math.dist(start, end)
        if length < 1:
            return []
        unit_x, unit_y = (end[0] - start[0]) / length, (end[1] - start[1]) / length
        margin_x, margin_y = unit_x * _CROSSWALK_MARGIN_METERS, unit_y * _CROSSWALK_MARGIN_METERS
        start, end = (start[0] - margin_x, start[1] - margin_y), (end[0] + margin_x, end[1] + margin_y)
        found = []
        nearby = itertools.chain.from_iterable(self._segments.get(cell, ()) for cell in _list_cells(start, end))
        for way_id, i in set(nearby):
            first, second = (self._network.points[node] for node in self._network.roads[way_id].nodes[i : i + 2])
            sine, along, fraction = _intersect(start, (unit_x, unit_y), first, second)
            is_within = 0 <= along <= length + 2 * _CROSSWALK_MARGIN_METERS and 0 <= fraction <= 1
            if abs(sine) >= _MINIMUM_CROSSING_SINE and is_within:
                road_length = math.dist(first, second)
                found.append((along, way_id, i, fraction * road_length, road_length))
        return sorted(found)

    def _mark(self, way_id: int, i: int, meters: float, road_length: float) -> int:
        """선분의 그 자리에 있는 노드. 가까이에 이미 있으면 그것을, 없으면 새로 만든 것을 돌려준다."""
        start, end = self._network.roads[way_id].nodes[i : i + 2]
        inserted = self._inserted[way_id, i]
        for place, node in [(0.0, start), (road_length, end), *inserted]:
            if abs(place - meters) <= _SAME_NODE_METERS:
                return node
        angle = self._network.measure_angle(start, end)
        node = self._network.add_node(self._network.move(start, angle, meters))
        inserted.append((meters, node))
        return node


class _Corners:
    """큰길 노드마다 이웃한 두 큰길 사이에 하나씩 둔 모퉁이 노드. 보행선과 골목은 가운데 노드 대신 모퉁이에 붙는다."""

    def __init__(self, network: _Network):
        self._network = network
        neighbors, elevated = defaultdict(set), set()
        for way in network.roads.values():
            for start, end in itertools.pairwise(way.nodes):
                neighbors[start].add(end)
                neighbors[end].add(start)
            if _is_elevated(way.tags):
                elevated.update(way.nodes)
        # 노드 → (방향, 큰길로 이어진 이웃 노드)를 방향순으로 놓은 것
        self.arms = {
            node: sorted((network.measure_angle(node, other), other) for other in others)
            for node, others in neighbors.items()
        }
        self.detours: dict[int, int] = {}  # 다리·굴의 모퉁이 → 이음선이 들르는 노드
        # corners[node][i] 는 i 번째 이웃과 다음 이웃 사이의 모퉁이다.
        self.corners = {node: self._make(node, node in elevated) for node in self.arms}

    def _make(self, node: int, is_elevated: bool) -> list[int]:
        arms = self.arms[node]
        if len(arms) == 1:
            return [node]
        corners = []
        for (angle, _), (next_angle, _) in zip(arms, arms[1:] + arms[:1], strict=True):
            half_gap = (next_angle - angle) % _FULL_TURN / 2
            meters = min(_SIDEWALK_METERS / max(math.sin(half_gap), 1e-6), 2 * _SIDEWALK_METERS)
            corner = self._network.add_node(
                self._network.move(node, angle + half_gap, _ELEVATED_METERS if is_elevated else meters)
            )
            if is_elevated:  # 이음선이 짧아져 비용이 줄지 않게 돌아가는 점을 둔다
                turning_point = self._network.move(node, angle + half_gap, (meters + _ELEVATED_METERS) / 2)
                self.detours[corner] = self._network.add_node(turning_point)
            corners.append(corner)
        return corners

    def find_beside(self, node: int, neighbor: int, is_left: bool) -> int:
        """node 에서 큰길 이웃 neighbor 로 갈 때 왼쪽이나 오른쪽에 있는 모퉁이."""
        index = [other for _, other in self.arms[node]].index(neighbor)
        return self.corners[node][index if is_left else index - 1]

    def find_toward(self, node: int, other: int) -> int:
        """node 에서 other 쪽으로 난 길이 지나는 모퉁이."""
        angle = self._network.measure_angle(node, other)
        index = min(range(len(self.arms[node])), key=lambda i: (angle - self.arms[node][i][0]) % _FULL_TURN)
        return self.corners[node][index]


class _Carriageways:
    """일방통행 큰길의 선분을 달리는 방향대로 모아, 왼쪽에 반대 방향 차도가 있는 도로를 가려낸다."""

    def __init__(self, network: _Network):
        self._network = network
        self._segments = defaultdict(set)  # 칸 → (시작, 끝)
        for road in network.roads.values():
            for segment in self._list_segments(road):
                for cell in _list_cells(*segment):
                    self._segments[cell].add(segment)

    def is_divided(self, road: _Way) -> bool:
        """도로 길이의 절반 넘게 왼쪽에 반대 방향 차도가 있으면 참. 일방통행이 아니면 거짓이다."""
        segments = self._list_segments(road)
        facing_meters = sum(math.dist(*segment) for segment in segments if self._faces_opposite(*segment))
        return facing_meters > sum(math.dist(*segment) for segment in segments) / 2

    def _list_segments(self, road: _Way) -> list[tuple[_Point, _Point]]:
        oneway = _get_oneway(road.tags)
        if oneway not in ("yes", "-1"):
            return []
        nodes = road.nodes if oneway == "yes" else road.nodes[::-1]
        return list(itertools.pairwise(self._network.points[node] for node in nodes))

    def _faces_opposite(self, start: _Point, end: _Point) -> bool:
        length = math.dist(start, end)
        if not length:
            return False
        left = (start[1] - end[1]) / length, (end[0] - start[0]) / length
        middle = (start[0] + end[0]) / 2, (start[1] + end[1]) / 2
        reach = middle[0] + left[0] * _MEDIAN_REACH_METERS, middle[1] + left[1] * _MEDIAN_REACH_METERS
        nearby = itertools.chain.from_iterable(self._segments.get(cell, ()) for cell in _list_cells(middle, reach))
        for other in set(nearby):
            sine, along, fraction = _intersect(middle, left, *other)
            if sine >= _MINIMUM_OPPOSITE_SINE and 0 < along <= _MEDIAN_REACH_METERS and 0 <= fraction <= 1:
                return True
        return False


class _Splitter:
    """큰길을 보행선으로 나누고, 붙은 길을 모퉁이로 옮기고, 건너는 이음선을 놓는다."""

    def __init__(self, network: _Network, corners: _Corners):
        self._network = network
        self._corners = corners
        self._carriageways = _Carriageways(network)
        self._joined: set[int] = set()  # 큰길이 아닌 길이 붙은 큰길 노드
        self._kinds: dict[int, int] = defaultdict(int)  # 큰길 노드 → 지나는 가장 큰 도로의 _UNMARKED_KINDS 번호
        for way in network.roads.values():
            kind = _UNMARKED_KINDS.index(way.tags["highway"].removesuffix("_link").replace("trunk", "primary"))
            for node in way.nodes:
                self._kinds[node] = max(self._kinds[node], kind)

    def split(self, chains: list[list[int]]) -> None:
        for way in self._network.roads.values():
            self._add_sidewalks(way)
            way.tags = {**way.tags, "foot": "no"}
        for way_id, way in self._network.ways.items():
            if way_id not in self._network.roads:
                self._move_to_corners(way)
        self._link_carriageways(chains)
        self._link_corners()

    def _add_sidewalks(self, road: _Way) -> None:
        kept = {key: road.tags[key] for key in ("name", "layer", "bridge", "tunnel") if key in road.tags}
        # use_sidepath 는 OTP 가 원래 도로도 타게 하므로 옮기지 않는다.
        if road.tags.get("bicycle") in ("no", "dismount"):
            kept["bicycle"] = road.tags["bicycle"]
        tags = {**_SIDEWALK, **kept}
        median_tags = {**tags, "highway": _MEDIAN_HIGHWAY}
        if road.tags["highway"].startswith("trunk"):  # 자동차 전용에 가까운 길이 많아 원래의 높은 비용을 지킨다
            tags = {**road.tags, "motor_vehicle": "no", "bicycle": "no", "foot": road.tags.get("foot", "yes")}
            median_tags = tags
        oneway, is_divided = _get_oneway(road.tags), self._carriageways.is_divided(road)
        for is_left in (True, False):
            # 자전거가 차로 방향대로만 타도록 노드 순서를 맞춘다.
            is_backward = oneway == "-1" or (oneway != "yes" and is_left)
            is_median = is_divided and is_left == (oneway == "yes")
            for nodes in self._trace_side(road.nodes, is_left):
                side_tags = median_tags if is_median else tags
                self._network.new_ways.append(_Way(side_tags, nodes[::-1] if is_backward else nodes))

    def _trace_side(self, nodes: list[int], is_left: bool) -> list[list[int]]:
        """도로 한쪽의 모퉁이들을 이은 선. 다른 큰길이 끼어든 교차로에서는 끊긴다."""
        lines: list[list[int]] = []
        for start, end in itertools.pairwise(nodes):
            first = self._corners.find_beside(start, end, is_left)
            second = self._corners.find_beside(end, start, not is_left)
            if lines and lines[-1][-1] == first:
                lines[-1].append(second)
            else:
                lines.append([first, second])
        return lines

    def _move_to_corners(self, way: _Way) -> None:
        """큰길 노드를 모퉁이로 바꾼다. 큰길을 가로지르는 보행로는 가운데 노드를 거쳐 잇고, 차도는 거기서 두 길로 끊는다."""
        joined = [node for node in way.nodes if node in self._corners.arms]
        self._joined.update(joined)
        if not joined or len(way.nodes) < 2 or way.tags.get("area") == "yes":  # 면은 모양을 지키고 이음선으로만 잇는다
            return
        parts: list[list[int]] = [[]]
        for i, node in enumerate(way.nodes):
            if node not in self._corners.arms:
                parts[-1].append(node)
                continue
            neighbors = [*way.nodes[max(i - 1, 0) : i], *way.nodes[i + 1 : i + 2]]
            sides = [self._corners.find_toward(node, neighbor) for neighbor in neighbors]
            if len(set(sides)) == 1:
                parts[-1].append(sides[0])
            elif way.tags.get("highway", "platform") in _FOOTPATHS:
                parts[-1] += [sides[0], node, sides[1]]
            else:
                parts[-1].append(sides[0])
                parts.append([sides[1]])
        way.nodes, *others = [part for part in parts if len(part) > 1]
        self._network.new_ways += [_Way(way.tags, nodes) for nodes in others]

    def _link_carriageways(self, chains: list[list[int]]) -> None:
        """방향별로 나뉜 두 차도를 한 횡단보도가 지나면 두 차도의 마주 보는 모퉁이를 잇는다."""
        for start, end in itertools.chain.from_iterable(itertools.pairwise(chain) for chain in chains):
            if start == end or end in [neighbor for _, neighbor in self._corners.arms[start]]:
                continue
            corners = [self._corners.find_toward(start, end), self._corners.find_toward(end, start)]
            if corners[0] != corners[1]:
                self._network.new_ways.append(_Way(_CROSSWALK, corners))

    def _link_corners(self) -> None:
        """건널 이유가 있는 노드(교차로, 다른 길이 붙은 곳, 횡단보도)마다 모퉁이와 가운데 노드를 잇는다."""
        for node, corners in self._corners.corners.items():
            is_crosswalk = node in self._network.crosswalk_nodes
            if len(corners) == 1 or (len(corners) == 2 and not is_crosswalk and node not in self._joined):
                continue
            tags = _CROSSWALK if is_crosswalk else {**_UNMARKED, "highway": _UNMARKED_KINDS[self._kinds[node]]}
            for corner in corners:
                turning_points = [self._corners.detours[corner]] if corner in self._corners.detours else []
                self._network.new_ways.append(_Way(tags, [corner, *turning_points, node]))


def _write(network: _Network, source_path: str, output_path: str) -> None:
    """원본을 옮겨 쓰면서 바뀐 길을 바꾸고 새 노드와 길을 더한다. pbf 의 노드, way, relation 순서를 지킨다."""
    nodes = [
        osmium.osm.mutable.Node(id=node, location=(x / _METERS_PER_LONGITUDE, y / _METERS_PER_LATITUDE))
        for node, (x, y) in network.new_points.items()
    ]
    ways = [
        osmium.osm.mutable.Way(id=_FIRST_ID + i, tags=way.tags, nodes=way.nodes)
        for i, way in enumerate(network.new_ways)
    ]
    # 쓰다가 끊긴 pbf 도 오류 없이 읽히므로 다 쓴 뒤에 바꿔 넣는다.
    temporary_path = output_path.replace(".osm.pbf", ".writing.osm.pbf")
    with osmium.SimpleWriter(temporary_path, overwrite=True) as writer:
        for item in osmium.FileProcessor(source_path):
            if not item.is_node():
                _write_all(writer, nodes)
            if item.is_relation():
                _write_all(writer, ways)
            if item.is_way() and item.id in network.ways:
                way = network.ways[item.id]
                item = item.replace(tags=way.tags, nodes=way.nodes)
            writer.add(item)
        _write_all(writer, nodes)
        _write_all(writer, ways)
    os.replace(temporary_path, output_path)


def _write_all(writer: osmium.SimpleWriter, items: list) -> None:
    """items 를 쓰고 비운다. 두 번 불러도 한 번만 쓰인다."""
    for item in items:
        writer.add(item)
    items.clear()


def split_roads(source_path: str, crossings_path: str, output_path: str) -> None:
    """source_path 의 큰길을 crossings_path 의 횡단보도로 건너는 양쪽 보행선으로 나눠 output_path 에 쓴다."""
    network = _Network(source_path)
    chains = _CrosswalkInserter(network).insert(crossings_path)
    _Splitter(network, _Corners(network)).split(chains)
    _write(network, source_path, output_path)
    print(
        f"큰길 {len(network.roads)}개를 나눔, 걷지 못하게 한 지하차도 {len(network.underpasses)}개, "
        f"새 노드 {len(network.new_points)}개, 새 길 {len(network.new_ways)}개 → {output_path}"
    )


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    for path in (_SOURCE_PATH, _CROSSINGS_PATH):
        if not os.path.exists(path):
            print(f"입력 없음: {path}", file=sys.stderr)
            return 1
    split_roads(_SOURCE_PATH, _CROSSINGS_PATH, _OUTPUT_PATH)
    return 0


if __name__ == "__main__":
    sys.exit(main())
