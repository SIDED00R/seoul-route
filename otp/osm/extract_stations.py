"""seoul.osm.pbf 에서 도시철도·철도 역 노드를 CSV로 추출한다. GTFS 생성기가 승강장 중심으로 쓴다."""

import argparse
import csv
import os
import sys

import osmium

_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_SOURCE_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "subway-stations.csv")
_KINDS = ("subway", "light_rail", "train")


def _is_station(tags: osmium.osm.TagList) -> bool:
    """railway=station·halt 이면서 도시철도·철도 역인 노드."""
    if tags.get("railway") not in ("station", "halt"):
        return False
    return tags.get("station") in _KINDS or any(tags.get(kind) == "yes" for kind in _KINDS)


class _Handler(osmium.SimpleHandler):
    def __init__(self):
        super().__init__()
        self.rows = []

    def node(self, node: osmium.osm.Node) -> None:
        if _is_station(node.tags):
            self.rows.append((f"{node.location.lat:.6f}", f"{node.location.lon:.6f}", node.tags.get("name", "")))


def main() -> int:
    argparse.ArgumentParser(description=__doc__).parse_args()
    if not os.path.exists(_SOURCE_PATH):
        print(f"입력 없음: {_SOURCE_PATH}", file=sys.stderr)
        return 1
    handler = _Handler()
    handler.apply_file(_SOURCE_PATH)
    handler.rows.sort()
    with open(_OUTPUT_PATH, "w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["lat", "lon", "name"])
        writer.writerows(handler.rows)
    print(f"역 {len(handler.rows)}개 → {_OUTPUT_PATH}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
