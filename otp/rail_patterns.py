"""GTFS 의 지하철·철도 열차를 운행 순서(노선, 정차역, 소요 시간)로 묶고 역마다 승강장 번호를 붙여 저장한다.

승강장 번호는 OSM 노선 관계의 정차 위치 노드(local_ref)에서 읽고 subway-overrides.json 으로 채운다. 서버가 승강장 안내와 다음 열차 시간에 쓴다.
"""

import argparse
import csv
import io
import json
import os
import statistics
import sys
import zipfile
from collections import defaultdict
from collections.abc import Iterator
from dataclasses import dataclass

import osmium
from subway_overrides import apply_platforms, load_overrides

_DATA_DIRECTORY = os.path.join(os.path.dirname(__file__), "data")
_GTFS_PATH = os.path.join(_DATA_DIRECTORY, "seoul-gtfs.zip")
_OSM_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "rail-patterns.json")
_BUS_ROUTE_TYPE = "3"
_OSM_ROUTES = ("subway", "train", "light_rail")
# 급행이 한 번에 건너뛰는 역 수의 상한. 순환선을 거꾸로 도는 열차를 급행으로 보지 않게 막는다.
_MAXIMUM_SKIPPED_STATIONS = 15
# 급행은 여러 곳에서 역을 건너뛴다. 한 곳뿐이면 원본 시간표에서 정차역이 빠진 완행으로 본다.
_MINIMUM_EXPRESS_GAPS = 2
# 직통열차가 중간역을 한 번에 건너뛰어, 한 곳만 건너뛰어도 급행인 노선.
_NONSTOP_LINE = "공항철도"
# 정차역이 이만큼 겹치지 않는 OSM 노선의 승강장 번호는 쓰지 않는다. 측정 없이 정한 값이다.
_MINIMUM_SIMILARITY = 0.6


@dataclass(frozen=True)
class RailPattern:
    """정차역이 같은 열차 묶음. seconds 는 첫 역 출발부터 각 역 도착까지의 중앙값이다."""

    line: str
    stations: tuple[str, ...]
    seconds: tuple[int, ...]


@dataclass(frozen=True)
class _OsmRoute:
    line: str
    stations: tuple[str, ...]
    platforms: tuple[str, ...]  # 번호를 모르는 역은 빈 문자열


def normalize_station(name: str) -> str:
    """괄호와 끝의 "역" 을 떼어 이름을 비교용으로 맞춘다("교대(법원.검찰청)" → "교대", "서울역" → "서울")."""
    name = name.split("(")[0].strip()
    return name[:-1] if len(name) > 2 and name.endswith("역") else name


def load_rail_patterns(gtfs_path: str = _GTFS_PATH) -> tuple[list[RailPattern], dict[str, int]]:
    """운행 순서 목록과 trip_id → 목록 번호를 돌려준다."""
    with zipfile.ZipFile(gtfs_path) as archive:
        line_by_trip = read_rail_trips(archive)
        name_by_stop = {row["stop_id"]: normalize_station(row["stop_name"]) for row in read_rows(archive, "stops.txt")}
        stops_by_trip = defaultdict(list)
        for row in read_rows(archive, "stop_times.txt"):
            if row["trip_id"] in line_by_trip:
                stop = (int(row["stop_sequence"]), _to_seconds(row["arrival_time"]), name_by_stop[row["stop_id"]])
                stops_by_trip[row["trip_id"]].append(stop)

    trips_by_key = defaultdict(list)
    for trip_id, stops in stops_by_trip.items():
        stops.sort()
        trips_by_key[line_by_trip[trip_id], tuple(name for _, _, name in stops)].append(trip_id)
    patterns = []
    index_by_trip = {}
    for (line, stations), trip_ids in sorted(trips_by_key.items()):
        index_by_trip.update(dict.fromkeys(trip_ids, len(patterns)))
        patterns.append(RailPattern(line, stations, _measure_seconds([stops_by_trip[trip_id] for trip_id in trip_ids])))
    return patterns, index_by_trip


def read_rail_trips(archive: zipfile.ZipFile) -> dict[str, str]:
    """GTFS 의 지하철·철도 trip_id → 노선 이름."""
    line_by_route = {
        row["route_id"]: row["route_short_name"]
        for row in read_rows(archive, "routes.txt")
        if row["route_type"] != _BUS_ROUTE_TYPE
    }
    return {
        row["trip_id"]: line_by_route[row["route_id"]]
        for row in read_rows(archive, "trips.txt")
        if row["route_id"] in line_by_route
    }


def read_rows(archive: zipfile.ZipFile, name: str) -> Iterator[dict[str, str]]:
    """GTFS 의 name 파일을 한 행씩 읽는다."""
    with archive.open(name) as f:
        yield from csv.DictReader(io.TextIOWrapper(f, encoding="utf-8-sig"))


def _to_seconds(clock: str) -> int:
    hours, minutes, seconds = clock.split(":")
    return int(hours) * 3600 + int(minutes) * 60 + int(seconds)


def _measure_seconds(trips: list[list[tuple[int, int, str]]]) -> tuple[int, ...]:
    offsets_by_stop = zip(*([stop[1] - stops[0][1] for stop in stops] for stops in trips), strict=True)
    return tuple(int(statistics.median(offsets)) for offsets in offsets_by_stop)


def find_express_patterns(patterns: list[RailPattern]) -> set[int]:
    """급행 운행 순서의 번호. 같은 노선의 다른 열차가 서는 역을 건너뛰는 곳의 수로 가린다."""
    skipped_pairs = set()
    for pattern in patterns:
        for i, station in enumerate(pattern.stations):
            for later in pattern.stations[i + 2 : i + 2 + _MAXIMUM_SKIPPED_STATIONS]:
                if later == station:  # 6호선 응암처럼 두 번 서는 역은 다시 설 때 다른 역으로 떠난다
                    break
                skipped_pairs.add((pattern.line, station, later))
    express = set()
    for index, pattern in enumerate(patterns):
        hops = zip(pattern.stations, pattern.stations[1:], strict=False)
        gaps = sum((pattern.line, *hop) in skipped_pairs for hop in hops)
        if gaps >= (1 if pattern.line == _NONSTOP_LINE else _MINIMUM_EXPRESS_GAPS):
            express.add(index)
    return express


class _Handler(osmium.SimpleHandler):
    """노선 관계의 정차 위치와, 정차 위치 노드의 역 이름과 승강장 번호를 모은다."""

    def __init__(self):
        super().__init__()
        self.stop_by_node = {}
        self.members_by_relation = []

    def node(self, node: osmium.osm.Node) -> None:
        if node.tags.get("railway") == "stop" or node.tags.get("public_transport") == "stop_position":
            self.stop_by_node[node.id] = (normalize_station(node.tags.get("name", "")), node.tags.get("local_ref", ""))

    def relation(self, relation: osmium.osm.Relation) -> None:
        reference = relation.tags.get("ref", "")
        if relation.tags.get("route") not in _OSM_ROUTES or not reference:
            return
        nodes = [member.ref for member in relation.members if member.type == "n" and member.role.startswith("stop")]
        self.members_by_relation.append((_to_line(reference), nodes))


def _to_line(reference: str) -> str:
    """OSM 노선 ref("1", "수인·분당", "공항철도")를 GTFS 노선 이름으로 바꾼다.

    공항철도 직통열차(AREX)는 GTFS 노선과 맞추지 않는다. OSM 이 인천공항 두 역에 지금 쓰지 않는 옛 KTX 승강장을 적어 두었다.
    """
    if reference.isdigit():
        return f"{reference}호선"
    name = reference.replace("·", "")
    return name if name.endswith(("선", "철도")) else f"{name}선"


def _load_osm_routes(osm_path: str) -> list[_OsmRoute]:
    handler = _Handler()
    handler.apply_file(osm_path)
    routes = []
    for line, nodes in handler.members_by_relation:
        stops = [handler.stop_by_node.get(node, ("", "")) for node in nodes]
        routes.append(_OsmRoute(line, tuple(name for name, _ in stops), tuple(platform for _, platform in stops)))
    return routes


def _find_platforms(pattern: RailPattern, routes: list[_OsmRoute]) -> list[str]:
    """역마다 이 열차가 서는 승강장 번호. 종착역과 번호를 하나로 정할 수 없는 역은 빈 문자열이다."""
    platforms = [
        _find_platform(pattern, station, following, routes)
        for station, following in zip(pattern.stations, pattern.stations[1:], strict=False)
    ]
    return [*platforms, ""]


def _find_platform(pattern: RailPattern, station: str, following: str, routes: list[_OsmRoute]) -> str:
    platforms_by_similarity = defaultdict(set)
    for route in routes:
        if station not in route.stations or following not in route.stations:
            continue
        i = route.stations.index(station)
        if following in route.stations[i + 1 :]:
            platforms_by_similarity[_measure_similarity(pattern, route)].add(route.platforms[i])
    if not platforms_by_similarity:
        return ""
    if len(set.union(*platforms_by_similarity.values())) == 1:
        return min(set.union(*platforms_by_similarity.values()))
    # 완행과 급행, 시발역에 따라 승강장이 갈리면 정차역이 가장 비슷한 노선을 따른다.
    best = max(platforms_by_similarity)
    closest = platforms_by_similarity[best]
    return min(closest) if best >= _MINIMUM_SIMILARITY and len(closest) == 1 else ""


def _measure_similarity(pattern: RailPattern, route: _OsmRoute) -> float:
    ours, theirs = set(pattern.stations), set(route.stations)
    return len(ours & theirs) / len(ours | theirs)


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    for path in (_GTFS_PATH, _OSM_PATH):
        if not os.path.exists(path):
            print(f"입력 없음: {path}", file=sys.stderr)
            return 1
    patterns, index_by_trip = load_rail_patterns()
    express = find_express_patterns(patterns)
    routes = _load_osm_routes(_OSM_PATH)
    rules = load_overrides()["platforms"]
    entries = []
    for index, pattern in enumerate(patterns):
        platforms = _find_platforms(pattern, [route for route in routes if route.line == pattern.line])
        platforms = apply_platforms(rules, pattern.line, pattern.stations, platforms, is_express=index in express)
        entry = {
            "line": pattern.line,
            "express": index in express,
            "stations": pattern.stations,
            "seconds": pattern.seconds,
        }
        if any(platforms):
            entry["platforms"] = platforms
        entries.append(entry)
    with open(_OUTPUT_PATH, "w", encoding="utf-8") as f:
        json.dump({"patterns": entries, "trips": index_by_trip}, f, ensure_ascii=False, separators=(",", ":"))
    numbered = sum("platforms" in entries[index] for index in index_by_trip.values())
    print(
        f"운행 순서 {len(entries)}개(급행 {len(express)}개), "
        f"열차 {len(index_by_trip)}편(승강장 번호 있음 {numbered}편) → {_OUTPUT_PATH}"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
