"""OSM pbf 에서 보행 그래프를 만든다. scan_closed_ways·find_walk_gaps 가 같이 쓴다.

way 를 다섯 갈래로 나눈다(classify):
  walk     걷는다
  private  걷는다고 보되 따로 표시한다(access=private 등 — OTP 는 통과 교통을 막아 돌아갈 수 있다)
  blocked  지금은 못 걷지만 다시 열 후보다(길 성격 way 의 foot=no·access=no, highway=construction)
  cycle    보행 표시(foot)가 없는 자전거길. OTP 기본 매핑이 걷지 못하게 한다(2026-10-01 실측: foot 없는 cycleway 12곳
           모두 OTP 도보가 길 길이보다 길고, foot=yes 12곳은 같다). 다시 열 후보로 다룬다
  none     못 걷고 후보도 아니다(자동차 전용, 큰길의 foot=no·use_sidepath 등)
OTP 'default' 태그 매핑을 거칠게 흉내 낸 것이다. 면(area=yes)은 둘레만 잇는다(OTP 는 면 안을 가로지른다).
"""

import heapq
import math
from dataclasses import dataclass, field

import osmium

NONE_HIGHWAY = {
    "motorway",
    "motorway_link",
    "proposed",
    "abandoned",
    "razed",
    "raceway",
    "bus_guideway",
    "busway",
    "escape",
    "corridor_proposed",
}
# 다시 열 후보가 될 수 있는 길 성격 highway. 큰길(trunk·primary 등)의 foot=no 는 실제 보행 금지일 때가 많아 뺀다.
PATHLIKE_HIGHWAY = {
    "footway",
    "path",
    "pedestrian",
    "steps",
    "cycleway",
    "service",
    "residential",
    "living_street",
    "track",
    "unclassified",
    "bridleway",
    "corridor",
    "construction",
}
FOOT_ALLOW = {"yes", "designated", "permissive"}
DENY = {"no"}
PRIVATE = {"private", "customers", "destination", "delivery"}

WALK, PRIVATE_WALK, BLOCKED, CYCLE_ONLY, NONE = "walk", "private", "blocked", "cycle", "none"
CANDIDATE = {BLOCKED, CYCLE_ONLY}  # 그래프에 넣지 않고 다시 열 후보로 두는 갈래


def classify(tags: dict[str, str]) -> str:
    highway = tags.get("highway")
    if not highway or highway in NONE_HIGHWAY:
        return NONE
    foot = tags.get("foot", "")
    access = tags.get("access", "")
    pathlike = highway in PATHLIKE_HIGHWAY
    if highway == "construction":
        return BLOCKED
    if foot == "use_sidepath":
        return NONE
    if foot in DENY or (access in DENY and foot not in FOOT_ALLOW):
        return BLOCKED if pathlike else NONE
    if highway == "cycleway" and foot not in FOOT_ALLOW:
        return CYCLE_ONLY
    if foot in PRIVATE or (access in PRIVATE and foot not in FOOT_ALLOW):
        return PRIVATE_WALK
    return WALK


def measure_haversine_meters(latitude1: float, longitude1: float, latitude2: float, longitude2: float) -> float:
    earth_radius_meters = 6371008.8
    latitude1_radians, latitude2_radians = math.radians(latitude1), math.radians(latitude2)
    half_chord_squared = (
        math.sin((latitude2_radians - latitude1_radians) / 2) ** 2
        + math.cos(latitude1_radians)
        * math.cos(latitude2_radians)
        * math.sin(math.radians(longitude2 - longitude1) / 2) ** 2
    )
    return 2 * earth_radius_meters * math.asin(math.sqrt(half_chord_squared))


@dataclass
class Way:
    id: int
    walk_class: str
    nodes: list[int]
    tags: dict[str, str]
    timestamp: str  # ISO 날짜(편집일). pbf 에 없으면 빈 값
    length_meters: float


CELL = 0.001  # 격자 칸(도). 위도 약 111m


@dataclass
class FootGraph:
    coordinates: dict[int, tuple[float, float]] = field(default_factory=dict)
    adjacency: dict[int, list[tuple[int, float, int]]] = field(default_factory=dict)  # 노드 → (이웃, 길이, way id)
    ways: dict[int, Way] = field(default_factory=dict)  # walk·private·blocked way
    node_ways: dict[int, list[int]] = field(default_factory=dict)  # 노드 → 그 노드를 쓰는 way(walk·private·blocked)
    grid: dict[tuple[int, int], list[int]] = field(default_factory=dict)  # 걷는 그래프 노드의 격자 색인

    def add_way(self, way: Way, locations: list[tuple[float, float]]) -> None:
        self.ways[way.id] = way
        for node_id, location in zip(way.nodes, locations, strict=True):
            self.coordinates[node_id] = location
            self.node_ways.setdefault(node_id, []).append(way.id)
        if way.walk_class in CANDIDATE:
            return
        for start_node, end_node in zip(way.nodes, way.nodes[1:], strict=False):
            if start_node == end_node:
                continue
            meters = measure_haversine_meters(*self.coordinates[start_node], *self.coordinates[end_node])
            self.adjacency.setdefault(start_node, []).append((end_node, meters, way.id))
            self.adjacency.setdefault(end_node, []).append((start_node, meters, way.id))

    def build_grid(self) -> None:
        self.grid.clear()
        for node_id in self.adjacency:
            latitude, longitude = self.coordinates[node_id]
            self.grid.setdefault((int(latitude / CELL), int(longitude / CELL)), []).append(node_id)

    def find_nearby_nodes(self, latitude: float, longitude: float, radius_meters: float) -> list[tuple[float, int]]:
        """(lat, lon) 에서 radius_meters 안의 걷는 그래프 노드를 가까운 순으로."""
        reach_cells = int(radius_meters / 80) + 1  # 경도 칸은 서울에서 약 88m
        center_row, center_column = int(latitude / CELL), int(longitude / CELL)
        out = []
        for i in range(center_row - reach_cells, center_row + reach_cells + 1):
            for j in range(center_column - reach_cells, center_column + reach_cells + 1):
                for node_id in self.grid.get((i, j), ()):
                    meters = measure_haversine_meters(latitude, longitude, *self.coordinates[node_id])
                    if meters <= radius_meters:
                        out.append((meters, node_id))
        out.sort()
        return out

    def is_dead_end(self, node_id: int) -> bool:
        """걷는 way 하나의 끝점이고 다른 way(blocked·cycle 포함)와 만나지 않는 노드."""
        way_ids = self.node_ways.get(node_id, [])
        if len(way_ids) != 1:
            return False
        way = self.ways[way_ids[0]]
        if way.nodes[0] == way.nodes[-1]:
            return False
        return node_id in (way.nodes[0], way.nodes[-1])


def load(pbf: str, bbox: tuple[float, float, float, float] | None = None) -> FootGraph:
    """pbf 의 highway way 로 보행 그래프를 만든다. bbox=(min_lon, min_lat, max_lon, max_lat) 를 주면 그 안에 노드가
    하나라도 있는 way 만 넣는다."""
    graph = FootGraph()
    for osm_object in osmium.FileProcessor(pbf).with_locations():
        if not osm_object.is_way() or "highway" not in osm_object.tags:
            continue
        tags = dict(osm_object.tags)
        walk_class = classify(tags)
        if walk_class == NONE:
            continue
        nodes, locations = [], []
        for node_reference in osm_object.nodes:
            if not node_reference.location.valid():
                continue
            nodes.append(node_reference.ref)
            locations.append((node_reference.location.lat, node_reference.location.lon))
        if len(nodes) < 2:
            continue
        if bbox and not any(
            bbox[0] <= longitude <= bbox[2] and bbox[1] <= latitude <= bbox[3] for latitude, longitude in locations
        ):
            continue
        length = sum(
            measure_haversine_meters(*start, *end) for start, end in zip(locations, locations[1:], strict=False)
        )
        timestamp = (
            osm_object.timestamp.date().isoformat() if osm_object.timestamp and osm_object.timestamp.year > 1970 else ""
        )
        graph.add_way(Way(osm_object.id, walk_class, nodes, tags, timestamp, length), locations)
    graph.build_grid()
    return graph


Extra = dict[int, list[tuple[int, float, object]]]  # 노드 → (이웃, 길이, 표지) — 후보 간선


def is_in_bbox(coordinate: tuple[float, float], bbox: tuple[float, float, float, float]) -> bool:
    return bbox[0] <= coordinate[1] <= bbox[2] and bbox[1] <= coordinate[0] <= bbox[3]


def find_shortest_path(
    graph: FootGraph, source: int, destination: int, bbox: tuple[float, float, float, float], extra: Extra | None = None
) -> tuple[float, list[object]]:
    """bbox 안에서 source→destination 최단 거리(A*)와 그 경로가 지난 표지 목록(순서대로, 중복 없음). 없으면 (inf, []).

    표지는 extra 간선의 표지와, private way 를 지난 경우 ("P", way id) 다.
    """
    extra = extra or {}
    target_latitude, target_longitude = graph.coordinates[destination]
    distances = {source: 0.0}
    previous: dict[int, tuple[int, object]] = {}
    queue = [(measure_haversine_meters(*graph.coordinates[source], target_latitude, target_longitude), source)]
    done = set()
    while queue:
        _, current = heapq.heappop(queue)
        if current == destination:
            break
        if current in done:
            continue
        done.add(current)
        current_distance = distances[current]
        steps = [
            (neighbor, meters, ("P", way_id) if graph.ways[way_id].walk_class == PRIVATE_WALK else None)
            for neighbor, meters, way_id in graph.adjacency.get(current, ())
        ]
        for neighbor, meters, tag in steps + extra.get(current, []):
            neighbor_coordinate = graph.coordinates[neighbor]
            if neighbor in done or not is_in_bbox(neighbor_coordinate, bbox):
                continue
            candidate_distance = current_distance + meters
            if candidate_distance < distances.get(neighbor, math.inf):
                distances[neighbor] = candidate_distance
                previous[neighbor] = (current, tag)
                remaining = measure_haversine_meters(
                    neighbor_coordinate[0], neighbor_coordinate[1], target_latitude, target_longitude
                )
                heapq.heappush(queue, (candidate_distance + remaining, neighbor))
    if destination not in distances:
        return math.inf, []
    used, cursor = [], destination
    while cursor != source:
        cursor, tag = previous[cursor]
        if tag is not None and tag not in used:
            used.append(tag)
    used.reverse()
    return distances[destination], used
