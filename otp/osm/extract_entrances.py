"""seoul.osm.pbf 에서 운영 중인 지하철 출입구를 CSV로 추출한다."""

import argparse
import csv
import os
import sys

import osmium

_DATA_DIRECTORY = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "data")
_SOURCE_PATH = os.path.join(_DATA_DIRECTORY, "seoul.osm.pbf")
_OUTPUT_PATH = os.path.join(_DATA_DIRECTORY, "subway-entrances.csv")


class _Handler(osmium.SimpleHandler):
    def __init__(self):
        super().__init__()
        self.rows = []

    def node(self, node: osmium.osm.Node) -> None:
        if node.tags.get("railway") != "subway_entrance":
            return
        if "construction:railway" in node.tags:
            return
        if any("공사" in node.tags.get(key, "") for key in ("ref", "name", "description", "description:ko")):
            return
        self.rows.append(
            (
                f"{node.location.lat:.6f}",
                f"{node.location.lon:.6f}",
                node.tags.get("ref", ""),
                node.tags.get("name", ""),
            )
        )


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
        writer.writerow(["lat", "lon", "ref", "name"])
        writer.writerows(handler.rows)
    print(f"출입구 {len(handler.rows)}개 → {_OUTPUT_PATH}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
