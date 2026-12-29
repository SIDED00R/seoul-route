"""seoul.osm.pbf 에서 철도 노선 관계의 선로를 rail-ways.csv 로 뽑는다.

GTFS 생성기가 역 사이 경로선(shapes.txt)을 만들 때 쓴다. 파일이 없으면 생성기는 도시철도 shape 를 쓰지 않고, OTP 는
역 사이를 직선으로 잇는다. 백엔드는 surface 가 1 인 지상 선로로 앱이 지상 열차를 탔는지 판정한다.
"""

import argparse
import csv
import os
import sys

import osmium

_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_SOURCE_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "rail-ways.csv")
_ROUTES = ("subway", "train", "light_rail")
_TRACKS = ("rail", "subway", "light_rail")  # 관계에는 승강장(railway=platform) way 도 구성원으로 들어 있다


class _Relations(osmium.SimpleHandler):
    def __init__(self):
        super().__init__()
        self.route_references_by_way = {}  # way_id → 그 선로를 쓰는 노선 ref 집합

    def relation(self, relation: osmium.osm.Relation) -> None:
        if relation.tags.get("type") != "route" or relation.tags.get("route") not in _ROUTES:
            return
        route_reference = relation.tags.get("ref", "")
        if not route_reference:  # KTX·일반열차
            return
        for member in relation.members:
            if member.type == "w":
                self.route_references_by_way.setdefault(member.ref, set()).add(route_reference)


class _Ways(osmium.SimpleHandler):
    def __init__(self, route_references_by_way):
        super().__init__()
        self.route_references_by_way = route_references_by_way
        self.rows = []

    def way(self, way: osmium.osm.Way) -> None:
        route_references = self.route_references_by_way.get(way.id)
        if not route_references or way.tags.get("railway") not in _TRACKS:
            return
        surface = int(way.tags.get("tunnel") != "yes")
        for route_reference in sorted(route_references):
            for i, node_reference in enumerate(way.nodes):
                if node_reference.location.valid():
                    self.rows.append(
                        (
                            route_reference,
                            way.id,
                            i,
                            node_reference.ref,
                            f"{node_reference.location.lat:.6f}",
                            f"{node_reference.location.lon:.6f}",
                            surface,
                        )
                    )


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    if not os.path.exists(_SOURCE_PATH):
        print(f"입력 없음: {_SOURCE_PATH}", file=sys.stderr)
        return 1
    relations = _Relations()
    relations.apply_file(_SOURCE_PATH)
    ways = _Ways(relations.route_references_by_way)
    ways.apply_file(_SOURCE_PATH, locations=True)
    ways.rows.sort()
    with open(_OUTPUT_PATH, "w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["ref", "way_id", "seq", "node_id", "lat", "lon", "surface"])
        writer.writerows(ways.rows)
    route_references = {row[0] for row in ways.rows}
    tracks = {(row[0], row[1]) for row in ways.rows}
    print(f"노선 ref {len(route_references)}개, 선로 {len(tracks)}개, 점 {len(ways.rows)}개 → {_OUTPUT_PATH}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
