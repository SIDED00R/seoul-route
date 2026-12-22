"""서울 OSM에서 신호 횡단보도 노드를 crossings.csv로 추출한다.

명시적 신호 태그를 우선하고, 태그가 없으면 간선도로 등급으로 추정한다.
"""

import argparse
import csv
import os
import sys

import osmium

_SOURCE_PATH = os.path.join(os.path.dirname(__file__), "data", "seoul.osm.pbf")
_OUTPUT_PATH = os.path.join(os.path.dirname(__file__), "data", "crossings.csv")
_MAJOR = {"trunk", "primary", "secondary", "tertiary"}


class _Nodes(osmium.SimpleHandler):
    def __init__(self):
        super().__init__()
        self.tagged = {}  # id -> (lat, lon)  신호 태그 확정
        self.unknown = {}  # id -> (lat, lon)  태그 없음(도로 등급으로 판정)
        self.total = 0

    def node(self, node: osmium.osm.Node) -> None:
        if node.tags.get("highway") != "crossing":
            return
        self.total += 1
        crossing_kind, signals = node.tags.get("crossing", ""), node.tags.get("crossing:signals", "")
        location = (node.location.lat, node.location.lon)
        if crossing_kind == "traffic_signals" or signals == "yes":
            self.tagged[node.id] = location
        elif crossing_kind in ("uncontrolled", "unmarked") or signals == "no":
            return
        else:
            self.unknown[node.id] = location


class _Ways(osmium.SimpleHandler):
    def __init__(self, unknown):
        super().__init__()
        self.unknown = unknown
        self.on_major = set()

    def way(self, way: osmium.osm.Way) -> None:
        if way.tags.get("highway") not in _MAJOR:
            return
        for node_reference in way.nodes:
            if node_reference.ref in self.unknown:
                self.on_major.add(node_reference.ref)


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    if not os.path.exists(_SOURCE_PATH):
        print(f"입력 없음: {_SOURCE_PATH}", file=sys.stderr)
        return 1
    nodes = _Nodes()
    nodes.apply_file(_SOURCE_PATH)
    ways = _Ways(nodes.unknown)
    ways.apply_file(_SOURCE_PATH)
    rows = [
        (f"{latitude:.6f}", f"{longitude:.6f}", node_id, "tag")
        for node_id, (latitude, longitude) in nodes.tagged.items()
    ]
    rows += [
        (f"{latitude:.6f}", f"{longitude:.6f}", node_id, "road")
        for node_id, (latitude, longitude) in nodes.unknown.items()
        if node_id in ways.on_major
    ]
    rows.sort()
    with open(_OUTPUT_PATH, "w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["lat", "lon", "osm_id", "source"])
        writer.writerows(rows)
    print(
        f"횡단보도 노드 {nodes.total}개: 신호 태그 {len(nodes.tagged)}, 무태그 {len(nodes.unknown)} 중 간선 위 "
        f"{len(ways.on_major)} → 신호 횡단보도 {len(rows)}개 → {_OUTPUT_PATH}"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
