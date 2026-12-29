"""서울시 횡단보도와 OSM 횡단보도를 합쳐 crossings.csv(양 끝 좌표와 신호 유무)를 만든다.

먼저 fetch_seoul_crosswalks.py 로 서울시 자료를 받아 둔다. 신호 유무를 정하는 기준과 도로 아래 보행로도 함께 넣는 이유는
docs/crossing-wait.md 에 있다.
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

_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_OSM_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
_SEOUL_PATH = os.path.join(_DATA_DIRECTORY, "seoul-crosswalks.csv")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "crossings.csv")
_MAJOR = {"trunk", "primary", "secondary", "tertiary"}
_FOOTPATHS = {"footway", "path", "pedestrian", "cycleway", "steps", "corridor"}
# OSM 횡단보도는 점이라 도로 폭만큼의 선으로 바꾼다. 차로 수가 없으면 도로 등급별 폭을 쓴다. 측정 없이 정한 값이다.
_LANE_METERS = 3.2
_ROAD_METERS = {"trunk": 26.0, "primary": 24.0, "secondary": 20.0, "tertiary": 14.0}
_OTHER_ROAD_METERS = 8.0
# OSM 점이 서울시 선에서 이 거리 안이고 방향도 비슷하면 같은 횡단보도로 본다. 교차로에는 직각인 횡단보도가 붙어 있다.
_SAME_CROSSWALK_METERS = 20.0
_CELL_METERS = 100.0
_METERS_PER_LATITUDE = 110574.0
_METERS_PER_LONGITUDE = 111320.0 * math.cos(math.radians(37.55))

_Point = tuple[float, float]  # 서울 근처 평면 좌표(동쪽 m, 북쪽 m)
_Segment = tuple[_Point, _Point]


@dataclass
class _Crosswalk:
    ends: _Segment
    has_signal: bool
    source: str


@dataclass
class _OsmNode:
    """highway=crossing 노드. has_signal 은 태그가 없으면 None, road 는 지나는 차도의 (폭 m, 방향, 간선 여부)."""

    has_signal: bool | None
    is_marked: bool
    location: _Point = (0.0, 0.0)
    road: tuple[float, _Point, bool] | None = None


class _Grid:
    """선분을 _CELL_METERS 칸에 담아 둔다. 선분마다 붙인 값을 함께 돌려준다."""

    def __init__(self):
        self._cells = defaultdict(list)

    def add(self, segment: _Segment, value: object) -> None:
        (x1, y1), (x2, y2) = segment
        for column in range(int(min(x1, x2) // _CELL_METERS), int(max(x1, x2) // _CELL_METERS) + 1):
            for row in range(int(min(y1, y2) // _CELL_METERS), int(max(y1, y2) // _CELL_METERS) + 1):
                self._cells[column, row].append((segment, value))

    def find_near(self, point: _Point) -> list[tuple[_Segment, object]]:
        column, row = int(point[0] // _CELL_METERS), int(point[1] // _CELL_METERS)
        neighbors = itertools.product(range(column - 1, column + 2), range(row - 1, row + 2))
        return list(itertools.chain.from_iterable(self._cells.get(cell, ()) for cell in neighbors))


class _RoadHandler(osmium.SimpleHandler):
    """간선도로 선분과 도로 아래 보행로를 모으고, 횡단보도 노드에 그 노드를 지나는 가장 넓은 차도를 붙인다."""

    def __init__(self, nodes: dict[int, _OsmNode]):
        super().__init__()
        self.nodes = nodes
        self.major_segments = _Grid()
        self.underpasses: set[tuple[int, int, int, int]] = set()  # 양 끝 위도·경도(0.00001도 단위)

    def way(self, way: osmium.osm.Way) -> None:
        kind = way.tags.get("highway", "")
        if kind in _FOOTPATHS and _is_underpass(way.tags):
            points = [_list_polyline_points(node.lat, node.lon) for node in way.nodes]
            for starts, ends in zip(points, points[1:], strict=False):
                self.underpasses.update((*start, *end) for start, end in itertools.product(starts, ends))
        if not kind or kind in _FOOTPATHS:
            return
        is_major = kind in _MAJOR
        lanes = way.tags.get("lanes", "")
        width_meters = int(lanes) * _LANE_METERS if lanes.isdigit() else _ROAD_METERS.get(kind, _OTHER_ROAD_METERS)
        points = [_to_plane(node.lat, node.lon) for node in way.nodes]
        if is_major:
            for segment in zip(points, points[1:], strict=False):
                self.major_segments.add(segment, None)
        for i, reference in enumerate(way.nodes):
            node = self.nodes.get(reference.ref)
            if node and (node.road is None or width_meters > node.road[0]):
                (x1, y1), (x2, y2) = points[max(i - 1, 0)], points[min(i + 1, len(points) - 1)]
                length_meters = math.hypot(x2 - x1, y2 - y1) or 1.0
                node.location = points[i]
                node.road = (width_meters, ((x2 - x1) / length_meters, (y2 - y1) / length_meters), is_major)


def _is_underpass(tags: osmium.osm.TagList) -> bool:
    """지하상가, 지하보도, 다리 밑 물가 길, 건물 통로처럼 옆에 횡단보도가 있어도 건널 수 없는 길인지."""
    return tags.get("layer", "").startswith("-") or tags.get("tunnel", "no") != "no"


def _list_polyline_points(latitude: float, longitude: float) -> list[tuple[int, int]]:
    """OTP 경로선에 나올 수 있는 노드의 위도·경도(0.00001도 단위).

    OTP 는 좌표를 0.00001도로 내림하는데, 길 중간의 점은 그 전에 0.000001도로 반올림한다. 어느 쪽인지 여기서는 모른다.
    """
    latitudes, longitudes = (
        {math.floor(degrees * 1e5), math.floor(round(degrees * 1e6) / 1e6 * 1e5)} for degrees in (latitude, longitude)
    )
    return list(itertools.product(latitudes, longitudes))


def _to_plane(latitude: float, longitude: float) -> _Point:
    return longitude * _METERS_PER_LONGITUDE, latitude * _METERS_PER_LATITUDE


def _find_middle(segment: _Segment) -> _Point:
    return (segment[0][0] + segment[1][0]) / 2, (segment[0][1] + segment[1][1]) / 2


def _measure_distance_meters(point: _Point, segment: _Segment) -> float:
    (x1, y1), (x2, y2) = segment
    delta_x, delta_y = x2 - x1, y2 - y1
    squared_length = delta_x**2 + delta_y**2
    fraction = ((point[0] - x1) * delta_x + (point[1] - y1) * delta_y) / squared_length if squared_length else 0.0
    fraction = min(1.0, max(0.0, fraction))
    return math.hypot(point[0] - x1 - fraction * delta_x, point[1] - y1 - fraction * delta_y)


def _measure_turn(start: _Point, end: _Point, point: _Point) -> float:
    """start 에서 end 로 갈 때 point 가 왼쪽이면 양수, 오른쪽이면 음수, 같은 직선 위면 0."""
    return (end[0] - start[0]) * (point[1] - start[1]) - (end[1] - start[1]) * (point[0] - start[0])


def _intersects(first: _Segment, second: _Segment) -> bool:
    """두 선분이 만나는지. 끝점이 닿은 것도 만난 것으로 본다(횡단보도가 도로의 꼭짓점을 지날 수 있다)."""
    return (
        _measure_turn(*first, second[0]) * _measure_turn(*first, second[1]) <= 0
        and _measure_turn(*second, first[0]) * _measure_turn(*second, first[1]) <= 0
    )


def _is_parallel(first: _Segment, second: _Segment) -> bool:
    """두 선이 이루는 각이 45도 이하인지."""
    (x1, y1), (x2, y2) = first
    (x3, y3), (x4, y4) = second
    dot = (x2 - x1) * (x4 - x3) + (y2 - y1) * (y4 - y3)
    return abs(dot) >= math.cos(math.radians(45)) * math.dist(*first) * math.dist(*second)


def _read_signal_tag(kind: str, signals: str) -> bool | None:
    """OSM crossing, crossing:signals 태그가 밝힌 신호 유무. 밝히지 않았으면 None."""
    if kind == "traffic_signals" or signals == "yes":
        return True
    if kind in ("uncontrolled", "unmarked") or signals == "no":
        return False
    return None


def _read_osm_nodes(osm_path: str) -> dict[int, _OsmNode]:
    nodes = {}
    tag_filter = osmium.filter.TagFilter(("highway", "crossing"))
    for node in osmium.FileProcessor(osm_path, osmium.osm.NODE).with_filter(tag_filter):
        kind = node.tags.get("crossing", "")
        is_marked = kind in ("marked", "uncontrolled", "zebra", "traffic_signals") or node.tags.get(
            "crossing:markings", "no"
        ) not in ("no", "")
        nodes[node.id] = _OsmNode(_read_signal_tag(kind, node.tags.get("crossing:signals", "")), is_marked)
    return nodes


def _read_seoul_crosswalks(seoul_path: str, major_segments: _Grid) -> list[_Crosswalk]:
    crosswalks = []
    with open(seoul_path, newline="", encoding="utf-8") as f:
        for row in csv.DictReader(f):
            start = _to_plane(float(row["start_lat"]), float(row["start_lon"]))
            end = _to_plane(float(row["end_lat"]), float(row["end_lon"]))
            nearby = major_segments.find_near(_find_middle((start, end)))
            crosses_major = any(_intersects((start, end), segment) for segment, _ in nearby)
            crosswalks.append(_Crosswalk((start, end), crosses_major, "seoul"))
    return crosswalks


def _make_line(node: _OsmNode) -> _Segment:
    """횡단보도 점을 지나고 도로에 수직인, 도로 폭만큼의 선."""
    width_meters, (direction_x, direction_y), _ = node.road
    x, y = node.location
    offset_x, offset_y = -direction_y * width_meters / 2, direction_x * width_meters / 2
    return (x - offset_x, y - offset_y), (x + offset_x, y + offset_y)


def _merge_osm(crosswalks: list[_Crosswalk], nodes: list[_OsmNode]) -> None:
    """OSM 신호 태그를 같은 자리의 서울시 횡단보도에 옮기고, 서울시 자료에 없는 OSM 횡단보도를 더한다."""
    seoul_lines = _Grid()
    for crosswalk in crosswalks:
        seoul_lines.add(crosswalk.ends, crosswalk)
    # 한 횡단보도에 점이 여럿이면 신호 있음이 이기도록 신호 있는 점을 나중에 옮긴다.
    for node in sorted(nodes, key=lambda node: node.has_signal is True):
        line = _make_line(node)
        same = [
            crosswalk
            for segment, crosswalk in seoul_lines.find_near(node.location)
            if _measure_distance_meters(node.location, segment) <= _SAME_CROSSWALK_METERS
            and _is_parallel(line, segment)
        ]
        if same:
            if node.has_signal is not None:
                nearest = min(same, key=lambda crosswalk: _measure_distance_meters(node.location, crosswalk.ends))
                nearest.has_signal = node.has_signal
            continue
        has_signal = node.road[2] if node.has_signal is None else node.has_signal
        if has_signal or node.is_marked:
            crosswalks.append(_Crosswalk(line, has_signal, "osm"))


def _write(crosswalks: list[_Crosswalk], underpasses: set[tuple[int, int, int, int]], output_path: str) -> None:
    rows = []
    for crosswalk in crosswalks:
        ends = []
        for x, y in crosswalk.ends:
            ends += [f"{y / _METERS_PER_LATITUDE:.6f}", f"{x / _METERS_PER_LONGITUDE:.6f}"]
        rows.append([*ends, int(crosswalk.has_signal), crosswalk.source, "crosswalk"])
    rows.sort()
    rows += [[*(f"{value / 1e5:.5f}" for value in ends), 0, "osm", "underpass"] for ends in sorted(underpasses)]
    with open(output_path, "w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["start_lat", "start_lon", "end_lat", "end_lon", "signal", "source", "kind"])
        writer.writerows(rows)


def merge_crossings(osm_path: str, seoul_path: str, output_path: str) -> None:
    """OSM 과 서울시 횡단보도를 합치고 도로 아래 보행로를 더해 output_path 에 쓴다."""
    nodes = _read_osm_nodes(osm_path)
    roads = _RoadHandler(nodes)
    way_filter = osmium.filter.KeyFilter("highway").enable_for(osmium.osm.WAY)
    roads.apply_file(osm_path, locations=True, filters=[way_filter])
    crosswalks = _read_seoul_crosswalks(seoul_path, roads.major_segments)
    seoul_count = len(crosswalks)
    _merge_osm(crosswalks, [node for node in nodes.values() if node.road])
    _write(crosswalks, roads.underpasses, output_path)
    print(
        f"횡단보도 {len(crosswalks)}곳(서울시 {seoul_count}, OSM 추가 {len(crosswalks) - seoul_count}), "
        f"신호 있음 {sum(crosswalk.has_signal for crosswalk in crosswalks)}곳, "
        f"도로 아래 보행로 {len(roads.underpasses)}행 → {output_path}"
    )


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    for path in (_OSM_PATH, _SEOUL_PATH):
        if not os.path.exists(path):
            print(f"입력 없음: {path}", file=sys.stderr)
            return 1
    merge_crossings(_OSM_PATH, _SEOUL_PATH, _OUTPUT_PATH)
    return 0


if __name__ == "__main__":
    sys.exit(main())
